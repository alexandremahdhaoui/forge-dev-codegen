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

const program = "../../internal/udprust/testdata/arena"

func inputOf(t *testing.T, cell string) GenerateInput {
	t.Helper()

	root := programtest.Copy(t, program)

	return GenerateInput{
		Name: "arena", Kind: "udp", Language: "rust",
		ProtoSpec: programtest.Read(t, root, "api/arena.v1.proto"),
		SrcDir:    filepath.Join(root, cell),
	}
}

func TestTheEngineFillsTheUdpRustCellOnly(t *testing.T) {
	for change, input := range map[string]func(*GenerateInput){
		"grpc": func(input *GenerateInput) { input.Kind = "grpc" },
		"go":   func(input *GenerateInput) { input.Language = "go" },
	} {
		refused := inputOf(t, "src/adapter/arena_client")
		input(&refused)

		if _, err := generate(refused); err == nil || !strings.Contains(err.Error(), change) {
			t.Errorf("%s was not refused by name: %v", change, err)
		}
	}
}

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const rightProto = `syntax = "proto3";
package sample.arena.v1;
service Arena {
  rpc Hello(Hello) returns (Welcome);
  rpc Leave(Nothing) returns (Nothing);
  rpc Listen(Nothing) returns (Nothing);
}
message Hello { string secret = 1; }
message Welcome { string greeting = 1; }
message Nothing {}
`

	const markedProto = `syntax = "proto3";
package sample.arena.v1;
service Arena {
  rpc Hello(Hello) returns (Welcome) { option idempotency_level = NO_SIDE_EFFECTS; }
}
message Hello { string secret = 1; }
message Welcome { string greeting = 1; }
`

	const wrongProto = `syntax = "proto3";
package sample.arena;
service Arena {
  rpc Hello(Hello) returns (Welcome);
}
message Hello {
  repeated string secret = 1;
}
message Welcome {
  bytes session_id = 1;
}
`

	const wrongSessions = `
layout:
  hello: Hallo
  goodbye: Goodby
`

	const wrongCalls = `
layout:
  hello: Hello
  calls:
    Hello:
      method: Session.open
      reply:
        name: greeting
    Leave:
      method: Game.move
    Listen:
      method: Game.leave
`

	const repliesWithoutEffect = `
layout:
  hello: Hello
  goodbye: Listen
  calls:
    Hello:
      method: Session.open
    Leave:
      method: Game.leave
      reply:
        name: greeting
    Listen:
      method: Game.end
      reply:
        name: greeting
`

	for name, test := range map[string]struct {
		proto, config string
		want          []string
	}{
		"two mappings for a reply without a field": {rightProto, repliesWithoutEffect, []string{
			`config:10: reply maps a field, and the message Nothing has no field, remove reply`,
			`config:14: reply maps a field, and the message Nothing has no field, remove reply`,
		}},
		"the package and two fields": {wrongProto, "", []string{
			`proto:2: the package "sample.arena" has no version, its last part is a version from v0 to v255 such as v1`,
			`proto:7: field "secret" of message "Hello" is repeated, udp-rust does not support repeated fields`,
			`proto:10: field "session_id" of message "Welcome" repeats the session id, every datagram carries the session id before the message`,
		}},
		"an rpc that is marked as reading": {markedProto, "", []string{
			`proto:4: rpc "Hello" carries the option idempotency_level, a client of udp-rust never repeats a call, so remove the option`,
		}},
		"the keys of the sessions": {rightProto, wrongSessions, []string{
			`config:3: layout.hello names Hallo, the rpcs are Hello, Leave, Listen`,
			`config:4: layout.goodbye names Goodby, the rpcs are Hello, Leave, Listen`,
		}},
		"a mapping and a method for a request without fields": {rightProto, wrongCalls, []string{
			`config:8: the mapping names "name", the fields of Welcome are greeting`,
			`config:9: rpc Leave calls Game.move: Step.mood gets no value, the request carries no field, name both alike or map a direct field with request`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			input := inputOf(t, "src/driver/udp")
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
	calls := map[string]any{"hello": "Hello", "goodbye": "Goodbye", "calls": map[string]any{
		"Count": entry("Game.count"), "Goodbye": entry("Game.end"), "Hello": entry("Session.open"), "Leave": entry("Game.leave"),
		"Measure": map[string]any{"method": "Game.measure", "request": renamed, "reply": renamed},
		"Move":    map[string]any{"method": "Game.move", "request": map[string]any{"sender": "sessionId"}},
	}}

	for cell, tc := range map[string]struct {
		layout map[string]any
		holds  string
	}{
		"src/adapter/arena_client": {nil, "pub struct ArenaUdpClient {"},
		"src/driver/udp":           {calls, "pub struct UdpDriver {"},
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

		if want := []string{"mod.rs", "zz_generated_cell.yaml", "zz_generated_wire.rs"}; !slices.Equal(paths, want) || !out.Manifest {
			t.Errorf("%s has the files %v, want %v", cell, paths, want)
		}
	}
}

func TestACellInAnyOtherDirectoryIsRefused(t *testing.T) {
	for _, cell := range []string{"src/udp", "src/driver/udp/v1", "udp"} {
		if _, err := NewHandlers().Generate(context.Background(), inputOf(t, cell)); err == nil || !strings.Contains(err.Error(), "src/driver") {
			t.Errorf("the cell %s was not refused with the right place: %v", cell, err)
		}
	}
}
