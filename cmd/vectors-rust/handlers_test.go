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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorsrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const smallSpec = `
paths:
  /greetings:
    post:
      operationId: createGreeting
      x-controller: greeting
      x-ports: [GreetingStore]
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Greeting"
      responses:
        "201":
          description: created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Greeting"
components:
  schemas:
    Greeting:
      type: object
      x-store:
        key: id
        lookups: []
        adapters: [sqlite]
      required: [id]
      properties:
        id:
          type: string
`

const smallVectors = `{
  "cases": [
    {
      "case": "creating_a_greeting_succeeds",
      "operation": "createGreeting",
      "input": { "id": "g1" },
      "controllerReply": { "id": "g1" },
      "expectedStatus": 201,
      "expectedBody": { "id": "g1" }
    }
  ]
}`

func TestTheEngineFillsTheVectorsCellOnly(t *testing.T) {
	generate := NewHandlers().Generate

	if _, err := generate(context.Background(), GenerateInput{Name: "svc", Kind: "hexagonal", OpenapiSpec: smallSpec, Vectors: smallVectors}); err == nil {
		t.Error("the hexagonal kind must be refused")
	}

	if _, err := generate(context.Background(), GenerateInput{Name: "svc", Kind: "vectors", Language: "go", OpenapiSpec: smallSpec, Vectors: smallVectors}); err == nil {
		t.Error("the go language must be refused")
	}

	out, err := generate(context.Background(), GenerateInput{Name: "svc", Kind: "vectors", Language: "rust", OpenapiSpec: smallSpec, Vectors: smallVectors})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	if len(out.Files) != 1 {
		t.Fatalf("want one file, got %d", len(out.Files))
	}

	if out.Files[0].Path != "tests/zz_generated_vectors.rs" {
		t.Fatalf("got path %q", out.Files[0].Path)
	}
}

func TestTheCasesOfAToolComeFromTheFileThatTheWiringNames(t *testing.T) {
	const demo = "../../demo/memo/cases"

	doc, err := os.ReadFile(filepath.Join(demo, "cases.yaml"))
	if err != nil {
		t.Fatalf("reading the cases: %v", err)
	}

	input := GenerateInput{Name: "memo", Kind: "vectors", Language: "rust", WiringSpec: string(doc), SrcDir: demo}

	out, err := NewHandlers().Generate(context.Background(), input)
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	if len(out.Files) != 1 || out.Files[0].Path != "zz_generated_cases.rs" {
		t.Fatalf("got the files %+v", out.Files)
	}

	withALayout, withASpec := input, input
	withALayout.Layout = map[string]interface{}{"push": []interface{}{"a"}}
	withASpec.OpenapiSpec = smallSpec

	for want, wrong := range map[string]GenerateInput{
		"layout.push has no meaning beside wiring.specPath, the only key is cell": withALayout,
		"openapi, proto and vectors belong to the vectors of a server":            withASpec,
	} {
		if _, err := NewHandlers().Generate(context.Background(), wrong); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

func TestTheCrateDirComesFromTheLayout(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "svc", Kind: "vectors", OpenapiSpec: smallSpec, Vectors: smallVectors,
		Layout: map[string]interface{}{"crateDir": "../svc"},
	})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	if out.Files[0].Path != "../svc/tests/zz_generated_vectors.rs" {
		t.Fatalf("got path %q", out.Files[0].Path)
	}
}

const callProto = `syntax = "proto3";

package songe.hello.v1;

service Hello {
  rpc Ping(PingRequest) returns (PingReply);
}

message PingRequest {
  string message = 1;
}

message PingReply {
  string message = 1;
}
`

const callVectors = `{
  "cases": [
    {
      "case": "grpc_ping_comes_back",
      "operation": "grpc_Ping",
      "input": { "message": "songe" },
      "controllerReply": { "message": "songe" }
    }
  ]
}`

func TestTheGrpcProtoComesFromTheFileLayoutGrpcProtoNames(t *testing.T) {
	src := t.TempDir()

	if err := os.WriteFile(filepath.Join(src, "hello.v1.proto"), []byte(callProto), 0o644); err != nil {
		t.Fatalf("writing the proto: %v", err)
	}

	out, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "songe-hello", Kind: "vectors", OpenapiSpec: smallSpec, Vectors: callVectors, SrcDir: src,
		Layout: map[string]interface{}{"grpcProto": "hello.v1.proto", "grpcCell": "grpc"},
	})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	if !strings.Contains(out.Files[0].Content, "async fn grpc_ping_comes_back() {") {
		t.Fatalf("the grpc vector never reached the file\n%s", out.Files[0].Content)
	}
}

func TestAGrpcProtoPathThatNamesNoFileIsRefusedByName(t *testing.T) {
	_, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "songe-hello", Kind: "vectors", OpenapiSpec: smallSpec, Vectors: callVectors, SrcDir: t.TempDir(),
		Layout: map[string]interface{}{"grpcProto": "missing.proto"},
	})

	want := "reading the document layout.grpcProto names, missing.proto"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("generating reported %v, want %q", err, want)
	}
}

func TestTheRetiredRngLayoutIsRefusedByName(t *testing.T) {
	_, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "songe-hello", Kind: "vectors", OpenapiSpec: smallSpec, Vectors: smallVectors,
		Layout: map[string]interface{}{"rng": map[string]interface{}{"trait": "Rng", "module": "udp::port::rng"}},
	})

	want := "reading layout.rng: it restates a port the cell already declares"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("generating reported %v, want %q", err, want)
	}
}

func TestTheSeededPortComesFromTheCounterTheCellDeclares(t *testing.T) {
	root := t.TempDir()

	cell := filepath.Join(root, "src", "udp")
	if err := os.MkdirAll(cell, 0o755); err != nil {
		t.Fatalf("standing up the cell: %v", err)
	}

	declaration := "layout:\n  cell: udp\n  ports:\n    - name: TickCounter\n      kind: countUp\n      adapters: [memory]\n"
	if err := os.WriteFile(filepath.Join(cell, "forge-dev.yaml"), []byte(declaration), 0o644); err != nil {
		t.Fatalf("writing the cell declaration: %v", err)
	}

	port, err := vectorsrust.SeededPortOfCell(root, "udp")
	if err != nil {
		t.Fatalf("reading the cell: %v", err)
	}

	if port == nil {
		t.Fatal("the counter the cell declares never became the seeded port")
	}

	want := vectorsrust.SeededPort{Trait: "TickCounter", Module: "udp::port::tick_counter", Method: "next", Returns: "u64"}
	if *port != want {
		t.Errorf("seeded port = %+v, want %+v", *port, want)
	}
}

func TestACellThatDeclaresNoCounterHasNoSeededPort(t *testing.T) {
	root := t.TempDir()

	cell := filepath.Join(root, "src", "udp")
	if err := os.MkdirAll(cell, 0o755); err != nil {
		t.Fatalf("standing up the cell: %v", err)
	}

	if err := os.WriteFile(filepath.Join(cell, "forge-dev.yaml"), []byte("layout:\n  cell: udp\n"), 0o644); err != nil {
		t.Fatalf("writing the cell declaration: %v", err)
	}

	port, err := vectorsrust.SeededPortOfCell(root, "udp")
	if err != nil || port != nil {
		t.Fatalf("seeded port = %+v, err = %v", port, err)
	}
}

const gatedProto = `syntax = "proto3";

package songe.combat.udp.v1;

service CombatDatagram {
  rpc Hello(Hello) returns (Welcome);
}

message Hello {
  string secret = 1;
}

message Welcome {
  string place = 1;
}
`

func writeManifest(t *testing.T, root string, m cellmanifest.Manifest) {
	t.Helper()

	if err := cellmanifest.Write(filepath.Join(root, "src", m.Cell, cellmanifest.FileName), m); err != nil {
		t.Fatalf("writing the %s manifest: %v", m.Cell, err)
	}
}

func TestTheGrantComesFromTheClientManifestOfTheRpcTheCellGateNames(t *testing.T) {
	root := t.TempDir()

	writeManifest(t, root, cellmanifest.Manifest{
		Version: cellmanifest.Version, Cell: "udp", Generator: "a test",
		Provides: cellmanifest.Provides{Adapters: []cellmanifest.Adapter{{
			Name: "combat_datagram_session_gate_client", Type: "CombatDatagramSessionGateClient",
			Module: "udp::adapter::combat_datagram_session_gate_client", Implements: "CombatDatagramSessionGate",
			Ports: []string{"WorldClient"}, Rpc: "VerifyAdmission",
		}}},
	})

	message := func(name string) cellmanifest.Message {
		return cellmanifest.Message{Type: name, Module: "world_client::types::world_messages", Fields: []cellmanifest.Field{
			{Name: "place", Number: 1, Kind: cellmanifest.FieldKindScalar, Scalar: "string"},
		}}
	}

	writeManifest(t, root, cellmanifest.Manifest{
		Version: cellmanifest.Version, Cell: "world_client", Generator: "a test",
		Provides: cellmanifest.Provides{Ports: []cellmanifest.Port{{
			Trait: "WorldClient", Module: "world_client::port::world_client",
			Rpcs: []cellmanifest.Rpc{{Name: "VerifyAdmission", Request: message("VerifyAdmissionRequest"), Reply: message("VerifyAdmissionReply")}},
		}}},
	})

	generate := func(grant string) (*GenerateOutput, error) {
		return NewHandlers().Generate(context.Background(), GenerateInput{
			Name: "songe-combat", Kind: "vectors", ProtoSpec: gatedProto,
			Vectors: `{"cases": [{"case": "c", "operation": "udp_hello", "input": {"sessionId": "0123456789abcdef", "secret": "open"}` + grant +
				`, "controllerReply": {"place": "glade"}, "expectedBody": {"place": "glade"}}]}`,
			Layout: map[string]interface{}{"crateDir": root, "cell": "udp", "hello": "Hello"},
		})
	}

	out, err := generate(`, "grant": {"place": "glade"}`)
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	want := `Admission::Admitted { grant: songe_combat::world_client::types::world_messages::VerifyAdmissionReply { place: "glade".to_string() } }`
	if !strings.Contains(out.Files[0].Content, want) {
		t.Fatalf("the emitted file lacks %q\n%s", want, out.Files[0].Content)
	}

	_, err = generate("")
	if err == nil || !strings.Contains(err.Error(), "the gate admits through a client adapter and the case names no grant") {
		t.Fatalf("a case with no grant under the client gate was not refused by name: %v", err)
	}
}

func TestTheVectorsDocumentComesFromTheFileLayoutVectorsNames(t *testing.T) {
	src := t.TempDir()

	if err := os.WriteFile(filepath.Join(src, "cases.json"), []byte(smallVectors), 0o644); err != nil {
		t.Fatalf("writing the vectors: %v", err)
	}

	out, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "svc", Kind: "vectors", OpenapiSpec: smallSpec, SrcDir: src,
		Layout: map[string]interface{}{"vectors": "cases.json"},
	})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	if !strings.Contains(out.Files[0].Content, "async fn creating_a_greeting_succeeds() {") {
		t.Fatalf("the vector never reached the file\n%s", out.Files[0].Content)
	}
}

func TestAModelWithNoVectorsAndNoLayoutVectorsIsRefused(t *testing.T) {
	_, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "svc", Kind: "vectors", OpenapiSpec: smallSpec,
	})

	want := "the model carries no vectors document and layout.vectors names no file"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("generating reported %v, want %q", err, want)
	}
}

func TestAVectorsPathThatNamesNoFileIsRefusedByName(t *testing.T) {
	_, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "svc", Kind: "vectors", OpenapiSpec: smallSpec, SrcDir: t.TempDir(),
		Layout: map[string]interface{}{"vectors": "missing.json"},
	})

	want := "reading the vectors document missing.json"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("generating reported %v, want %q", err, want)
	}
}

func TestALayoutPushThatIsNotAListOfNamesIsRefused(t *testing.T) {
	tests := []struct {
		name string
		push interface{}
		want string
	}{
		{
			name: "a bare string",
			push: "Counter",
			want: "reading layout.push: it is a list of rpc names",
		},
		{
			name: "a list holding a number",
			push: []interface{}{7},
			want: "reading layout.push entry 0: it is an rpc name",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewHandlers().Generate(context.Background(), GenerateInput{
				Name: "svc", Kind: "vectors", OpenapiSpec: smallSpec, Vectors: smallVectors,
				Layout: map[string]interface{}{"push": tc.push},
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("generating reported %v, want %q", err, tc.want)
			}
		})
	}
}

func TestAnRngLayoutOfAnyShapeIsRefusedByName(t *testing.T) {
	_, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "songe-hello", Kind: "vectors", OpenapiSpec: smallSpec, Vectors: smallVectors,
		Layout: map[string]interface{}{"rng": "TickCounter"},
	})

	want := "reading layout.rng: it restates a port the cell already declares"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("generating reported %v, want %q", err, want)
	}
}
