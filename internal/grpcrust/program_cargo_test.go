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
	programtest.CheckLayers(t, root, target)
}

func TestADifferenceBetweenTheProtoDocumentAndTheControllerIsRefusedUnlessTheMappingExplainsIt(t *testing.T) {
	const measure = "Measure: { method: Measure.measure, request: { label: type }, reply: { label: type } }"

	for what, tc := range map[string]struct{ cell, file, old, replacement, want string }{
		"an rpc without an entry":                   {"driver/grpc", driverCell, "    List: { method: Account.list }\n", "", "the rpc List has no entry in calls"},
		"an entry without an rpc":                   {"driver/grpc", driverCell, "    List: {", "    list: {", "calls names list, the rpcs are"},
		"a field that the controller lacks":         {"driver/grpc", driverCell, measure, "Measure: { method: Measure.measure }", "Measures.type has no field in Measures"},
		"a field of a reply without a mapping":      {"driver/grpc", driverCell, measure, "Measure: { method: Measure.measure, request: { label: type } }", "map a direct field with reply"},
		"a field that no message fills":             {"driver/grpc", callsFile, "  Refusal: { reason: string }", "  Refusal: { reason: string, code: string }", "Refusal.code gets no value"},
		"another type of a field":                   {"driver/grpc", callsFile, "    count: integer\n", "    count: string\n", "count"},
		"an optional number":                        {"driver/grpc", callsFile, "    count: integer\n", "    count: { optional: integer }\n", "count"},
		"a method that takes no input":              {"driver/grpc", callsFile, "refuse: { input: Refusal }", "refuse: {}", "the method takes no input"},
		"a reply without an answer":                 {"driver/grpc", callsFile, "open: { input: Account, answer: Account }", "open: { input: Account }", "the rpc answers Account, and the method has no answer"},
		"a method that needs a subject":             {"driver/grpc", callsFile, "refuse: { input: Refusal }\n", "refuse: { input: Refusal, subject: true }\n", "a gRPC request carries no ticket"},
		"a method that changes something":           {"driver/grpc", callsFile, "    methods:\n      closeAll: { answer: Account }\n", "    ports:\n      - kind: writeFile\n        spec:\n          directory: homeDir\n    methods:\n      closeAll:\n        changes: true\n", "only a command can show the changes and ask"},
		"a key of the old layout":                   {"driver/grpc", driverCell, "  calls:\n", "  side: server\n  calls:\n", `unknown key "side"`},
		"two services in one document":              {"driver/grpc", protoFile, "message Measures {", "service Second {\n  rpc List(ListRequest) returns (Accounts);\n}\n\nmessage Measures {", "declares 2 services, one cell holds one service"},
		"a document without a service":              {"adapter/ledger_client", protoFile, "service Ledger {\n  rpc Measure(Measures) returns (Measures);\n  rpc Open(OpenRequest) returns (Account);\n  rpc List(ListRequest) returns (Accounts);\n  rpc Refuse(RefuseRequest) returns (RefuseReply);\n  rpc CloseAll(CloseAllRequest) returns (CloseAllReply);\n}\n", "", "declares 0 services"},
		"another name than the directory of a cell": {"adapter/ledger_client", clientCell, "  specPath: ../../../api/ledger.v1.proto\n", "  specPath: ../../../api/ledger.v1.proto\nlayout: { cell: ledger }\n", `cell is "ledger"`},
		"calls of a client":                         {"adapter/ledger_client", clientCell, "  specPath: ../../../api/ledger.v1.proto\n", "  specPath: ../../../api/ledger.v1.proto\nlayout: { calls: {} }\n", "a client calls no controller"},
	} {
		t.Run(what, func(t *testing.T) {
			root := programtest.Copy(t, program)

			if strings.Contains(tc.replacement, "subject: true") {
				programtest.Change(t, root, callsFile, "errors:\n", "login: { adapters: [secret] }\nerrors:\n")
				programtest.Change(t, root, callsFile, "  ticketIsMissing", "  ticketIsAbsent")
			}

			if strings.Contains(tc.replacement, "changes: true") {
				programtest.Change(t, root, callsFile, "types:\n", "settings:\n  homeDir:\n    type: string\n    format: directory\n    x-env: HOME\n    description: Home directory of the user\ntypes:\n")
			}

			programtest.Change(t, root, tc.file, tc.old, tc.replacement)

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
	programtest.Change(t, root, callsFile, "list: { answer: { list: Account } }", "list: { stream: Account }")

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
