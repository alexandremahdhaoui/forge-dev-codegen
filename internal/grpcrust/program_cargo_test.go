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

package grpcrust_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	program    = "testdata/ledger"
	driverCell = "src/driver/grpc/forge-dev.yaml"
	clientCell = "src/adapter/ledger_client/forge-dev.yaml"
	callsFile  = "controllers.yaml"
	protoFile  = "api/ledger.v1.proto"
)

func TestTheProgramAnswersOverGRPCAsItsProtoDocumentSays(t *testing.T) {
	root := programtest.Copy(t, program)
	programtest.Build(t, root)
	target := t.TempDir()

	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")
	programtest.MustCargo(t, root, target, "test")

	printed := programtest.MustCargo(t, root, target, "test", "--test", "ledger", "a_call_to_a_silent_server", "--", "--nocapture")
	for _, operation := range []string{"List", "CloseAll"} {
		line := "calling " + operation + ": no answer came within the timeLimit of 500ms\n"
		if strings.Count(printed, line) != 1 {
			t.Errorf("the client does not print exactly one line %q\n%s", line, printed)
		}
	}

	printed = programtest.MustCargo(t, root, target, "test", "--test", "busy", "a_server_refuses", "--", "--nocapture")
	for _, refusal := range []string{"refusing Measure: the limit of 256 openRequests is reached\n", "refusing Measure: the message is longer than the limit of 4194304 bytes\n"} {
		if !strings.Contains(printed, refusal) {
			t.Errorf("the server does not print %q\n%s", refusal, printed)
		}
	}

	programtest.CheckLayers(t, root)
}

func TestADifferenceBetweenTheProtoDocumentAndTheControllerIsRefusedUnlessTheMappingExplainsIt(t *testing.T) {
	for what, tc := range map[string]struct{ cell, file, at, to, want string }{
		"an rpc without an entry":                   {"driver/grpc", driverCell, "layout calls List", "", "the rpc List has no entry in calls"},
		"an entry without an rpc":                   {"driver/grpc", driverCell, "layout calls List", "=> list", "calls names list, the rpcs are"},
		"a field that the controller lacks":         {"driver/grpc", driverCell, "layout calls Measure", "method: Measure.measure", "Measures.type has no field in Measures"},
		"a field of a reply without a mapping":      {"driver/grpc", driverCell, "layout calls Measure reply", "", "map a direct field with reply"},
		"a field that no message fills":             {"driver/grpc", callsFile, "types Refusal code", "string", "Refusal.code gets no value"},
		"another type of a field":                   {"driver/grpc", callsFile, "types Measures count", "string", "count"},
		"an optional number":                        {"driver/grpc", callsFile, "types Measures count", "optional: integer", "count"},
		"a method that takes no input":              {"driver/grpc", callsFile, "controllers Account methods refuse", "{}", "the method takes no input"},
		"a reply without an answer":                 {"driver/grpc", callsFile, "controllers Account methods open answer", "", "the rpc answers Account, and the method has no answer"},
		"a method that needs a subject":             {"driver/grpc", callsFile, "controllers Account methods refuse subject", "true", "a gRPC request carries no ticket"},
		"a method that changes something":           {"driver/grpc", callsFile, "controllers Account methods closeAll", "changes: true", "only a command can show the changes and ask"},
		"a key of the old layout":                   {"driver/grpc", driverCell, "layout side", "server", `unknown key "side"`},
		"two services in one document":              {"driver/grpc", protoFile, "message Measures {", "service Second {\n  rpc List(ListRequest) returns (Accounts);\n}\n\nmessage Measures {", "declares 2 services, one cell holds one service"},
		"a document without a service":              {"adapter/ledger_client", protoFile, "service Ledger {\n  rpc Measure(Measures) returns (Measures);\n  rpc Open(OpenRequest) returns (Account);\n  rpc List(ListRequest) returns (Accounts) {\n    option idempotency_level = NO_SIDE_EFFECTS;\n  }\n  rpc Refuse(RefuseRequest) returns (RefuseReply);\n  rpc CloseAll(CloseAllRequest) returns (CloseAllReply);\n}\n", "", "declares 0 services"},
		"another name than the directory of a cell": {"adapter/ledger_client", clientCell, "layout", "cell: ledger", `cell is "ledger"`},
		"calls of a client":                         {"adapter/ledger_client", clientCell, "layout", "calls: {}", "a client calls no controller"},
	} {
		t.Run(what, func(t *testing.T) {
			root := programtest.Copy(t, program)

			if strings.HasSuffix(tc.at, "subject") {
				programtest.Set(t, root, callsFile, "login", "adapters:\n  - secret")
				programtest.Set(t, root, callsFile, "errors ticketIsMissing", "=> ticketIsAbsent")
			}

			if tc.to == "changes: true" {
				programtest.Set(t, root, callsFile, "controllers Account ports", "- kind: writeFile\n  spec:\n    directory: homeDir")
			}

			if tc.file == protoFile {
				programtest.Change(t, root, tc.file, tc.at, tc.to)
			} else {
				programtest.Set(t, root, tc.file, tc.at, tc.to)
			}

			_, err := programtest.GenerateCell(t, root, tc.cell)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted a refusal that holds %q, got %v", tc.want, err)
			}

			t.Log(err)
		})
	}
}

func TestAMethodWithAStreamIsRefusedInAnRpc(t *testing.T) {
	root := programtest.Copy(t, program)
	programtest.Set(t, root, callsFile, "controllers Account methods list", "stream: Account")

	_, err := programtest.GenerateCell(t, root, "driver/grpc")
	if err == nil || !strings.Contains(err.Error(), "rpc List calls Account.list: the method gives a stream, and the rpc answers one message") {
		t.Fatalf("the stream was accepted: %v", err)
	}
}

func TestADirectoryOfAClientEndsWithTheWordClient(t *testing.T) {
	root := programtest.Copy(t, program)

	if err := os.Rename(filepath.Join(root, "src/adapter/ledger_client"), filepath.Join(root, "src/adapter/ledger")); err != nil {
		t.Fatal(err)
	}

	if _, err := programtest.GenerateCell(t, root, "adapter/ledger"); err == nil || !strings.Contains(err.Error(), "_client") {
		t.Fatalf("the name was accepted: %v", err)
	}
}

func TestACrateThatCargoTomlLacksIsRefusedByName(t *testing.T) {
	for _, cell := range []string{"driver/grpc", "adapter/ledger_client"} {
		root := programtest.Copy(t, program)
		programtest.Change(t, root, "Cargo.toml", "\ntonic = ", "\nother-tonic = ")

		if _, err := programtest.GenerateCell(t, root, cell); err == nil || !strings.Contains(err.Error(), "Cargo.toml names no tonic under [dependencies]") {
			t.Errorf("the missing crate was not refused in %s: %v", cell, err)
		}
	}
}

func TestTheManifestOfAClientCarriesEveryRpcWithItsMessagesAndARequiredEndpoint(t *testing.T) {
	files, err := programtest.GenerateCell(t, programtest.Copy(t, program), "adapter/ledger_client")
	if err != nil {
		t.Fatal(err)
	}

	manifest := files["src/adapter/ledger_client/zz_generated_cell.yaml"]

	for _, want := range []string{"trait: LedgerClient", "module: port::ledger_client", "name: CloseAll", "type: CloseAllReply", "type: Owner", "module: types::ledger_messages", "buildScript: zz_generated_build.rs", "required: true"} {
		if !strings.Contains(manifest, want) {
			t.Errorf("the manifest lacks %q\n%s", want, manifest)
		}
	}
}
