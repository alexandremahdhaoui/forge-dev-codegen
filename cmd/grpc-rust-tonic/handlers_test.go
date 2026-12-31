// Copyright 2024 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

const program = "../../internal/grpcrust/testdata/ledger"

func inputOf(t *testing.T, cell string) GenerateInput {
	t.Helper()

	root := programtest.Copy(t, program)

	return GenerateInput{
		Name: "ledger", Kind: "grpc", Language: "rust",
		ProtoSpec: programtest.Read(t, root, "api/ledger.v1.proto"),
		SrcDir:    filepath.Join(root, cell),
	}
}

func TestTheEngineFillsTheGrpcRustCellOnly(t *testing.T) {
	for change, input := range map[string]func(*GenerateInput){
		"rest-api": func(input *GenerateInput) { input.Kind = "rest-api" },
		"go":       func(input *GenerateInput) { input.Language = "go" },
	} {
		refused := inputOf(t, "src/adapter/ledger_client")
		input(&refused)

		if _, err := generate(refused); err == nil || !strings.Contains(err.Error(), change) {
			t.Errorf("%s was not refused by name: %v", change, err)
		}
	}
}

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const rightProto = `syntax = "proto3";
package ledger.v1;
message Refusal { string reason = 1; }
message Nothing {}
service Ledger {
  rpc Refuse(Refusal) returns (Nothing);
  rpc Close(Nothing) returns (Refusal);
}
`

	const wrongProto = `syntax = "proto3";
package ledger.v1;

/* A comment
   with two lines */
message Refusal {
  string reason = 0;
  Mood mood = 2; // a comment
}
message Nothing {}
service Ledger {
  rpc Refuse(Refusal) returns (Nothing);
  rpc Close(Nothing)
    returns (Everything);
}
`

	const wrongSyntax = `syntax = "proto3";
package ledger.v1;
message Refusal {
  map<string, string> reasons = 1;
}
`

	const twoServices = `syntax = "proto3";
message Nothing {}
service Ledger { rpc Close(Nothing) returns (Nothing); }
service Second { rpc Close(Nothing) returns (Nothing); }
`

	const wrongLayout = `
layout:
  calls:
    Refuse:
      method: Account.refuse
      request:
        reasons: reason
    Close:
      method: Account.closeAll
      reply:
        name: reason
`

	const wrongMethods = `
layout:
  calls:
    Refuse:
      method: Account.reject
    Wave:
      method: Account.refuse
`

	const replyWithoutEffect = `
layout:
  calls:
    Refuse:
      method: Account.refuse
      reply:
        reason: reason
    Close:
      method: Account.closeAll
      reply:
        accountId: reason
`

	for name, test := range map[string]struct {
		proto, config string
		want          []string
	}{
		"a mapping for a reply without a field": {rightProto, replyWithoutEffect, []string{
			`config:6: reply maps a field, and the message Nothing has no field, remove reply`,
		}},
		"two messages and two rpcs": {wrongProto, "", []string{
			`proto:7: reading message "Refusal": field "reason" has field number 0, proto3 field numbers start at 1`,
			`proto:8: reading message "Refusal": field "mood" references undefined message "Mood"`,
			`proto:13: reading service "Ledger": rpc "Close" references undefined message "Everything"`,
		}},
		"the syntax":   {wrongSyntax, "", []string{`proto:4: parsing message "Refusal": map fields are not supported`}},
		"two services": {twoServices, "", []string{`proto:4: the proto document declares 2 services, one cell holds one service`}},
		"two mappings": {rightProto, wrongLayout, []string{
			`config:7: the mapping names "reasons", the fields of Refusal are reason`,
			`config:11: the mapping names "name", the fields of Account are accountId, deputy, heirs, mood, owner`,
		}},
		"a wrong method and an unknown rpc": {rightProto, wrongMethods, []string{
			`config:5: controller Account has no method reject, the methods are closeAll, list, open, refuse`,
			`config:6: calls names Wave, the rpcs are Close, Refuse`,
		}},
		"an entry without a value beside a wrong method": {rightProto, "layout:\n  calls:\n    Close:\n    Refuse:\n      method: Account.reject\n", []string{
			`config:3: calls Close: it has no value`,
			`config:5: controller Account has no method reject, the methods are closeAll, list, open, refuse`,
		}},
		"an rpc without an entry": {rightProto, "layout:\n  calls:\n    Refuse:\n      method: Account.refuse\n", []string{
			`config:2: the rpc Close has no entry in calls, write method: Controller.method below Close to name the method that answers it`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			input := inputOf(t, "src/driver/grpc")
			input.ProtoSpec = test.proto

			if err := yaml.Unmarshal([]byte(test.config), &input); err != nil {
				t.Fatalf("reading the config: %v", err)
			}

			_, build := generate(input)

			answer, err := NewHandlers().Generate(context.Background(), input)
			if err != nil {
				t.Fatalf("the check answers no refusal: %v", err)
			}

			refusaltest.CheckAgainstTheBuild(t, map[string]string{refusal.Config: test.config}, build, answer.Refusals, test.want...)
		})
	}
}

func TestTheDirectoryOfTheCellDecidesBetweenAClientAndADriver(t *testing.T) {
	entry := func(method string) map[string]any { return map[string]any{"method": method} }
	renamed := map[string]any{"label": "type"}
	calls := map[string]any{"calls": map[string]any{
		"CloseAll": entry("Account.closeAll"), "List": entry("Account.list"), "Open": entry("Account.open"), "Refuse": entry("Account.refuse"),
		"Measure": map[string]any{"method": "Measure.measure", "request": renamed, "reply": renamed},
	}}

	for cell, tc := range map[string]struct {
		layout map[string]any
		holds  string
		files  []string
	}{
		"src/adapter/ledger_client": {nil, "pub struct LedgerGrpcClient {", []string{"mod.rs", "zz_generated_build.rs", "zz_generated_cell.yaml", "zz_generated_ledger.proto", "zz_generated_wire.rs"}},
		"src/driver/grpc":           {calls, "pub struct GrpcDriver {", []string{"mod.rs", "zz_generated_build.rs", "zz_generated_cell.yaml", "zz_generated_connection.rs", "zz_generated_ledger.proto", "zz_generated_wire.rs"}},
	} {
		input := inputOf(t, cell)
		input.Layout = tc.layout

		out, err := NewHandlers().Generate(context.Background(), input)
		if err != nil {
			t.Fatalf("generating %s: %v", cell, err)
		}

		paths := []string{}

		for _, f := range out.Files {
			paths = append(paths, f.Path)

			if f.Path == "mod.rs" && !strings.Contains(f.Content, tc.holds) {
				t.Errorf("%s lacks %q\n%s", cell, tc.holds, f.Content)
			}
		}

		slices.Sort(paths)

		if !slices.Equal(paths, tc.files) || !out.Manifest {
			t.Errorf("%s has the files %v, want %v", cell, paths, tc.files)
		}
	}
}

func TestACellInAnyOtherDirectoryIsRefused(t *testing.T) {
	for _, cell := range []string{"src/grpc", "src/driver/grpc/v1", "grpc"} {
		if _, err := NewHandlers().Generate(context.Background(), inputOf(t, cell)); err == nil || !strings.Contains(err.Error(), "src/driver") {
			t.Errorf("the cell %s was not refused with the right place: %v", cell, err)
		}
	}
}
