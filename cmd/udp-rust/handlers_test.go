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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/grpcrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const smallProto = `syntax = "proto3";

package songe.hello.udp.v1;

service HelloDatagram {
  rpc Echo(Echo) returns (Echo);
}

message Echo {
  string payload = 1;
  uint64 count = 2;
}
`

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

const worldProto = `syntax = "proto3";

package songe.world.v1;

service World {
  rpc VerifyAdmission(VerifyAdmissionRequest) returns (VerifyAdmissionReply);
}

message VerifyAdmissionRequest {
  string secret = 1;
}

message VerifyAdmissionReply {
  string place = 1;
}
`

func gatedInput(srcDir string, gate map[string]interface{}) GenerateInput {
	return GenerateInput{
		Name: "songe-combat", Kind: "udp", ProtoSpec: gatedProto, SrcDir: srcDir,
		Layout: map[string]interface{}{"hello": "Hello", "gate": gate},
	}
}

func TestAGateThatBreaksItsFormIsRefusedNamingTheAllowedKeys(t *testing.T) {
	block := map[string]interface{}{"port": "WorldClient"}

	for name, tc := range map[string]struct {
		key   string
		value interface{}
		want  string
	}{
		"an unknown key":                  {"timeout", "2s", `reading layout.gate: it carries key "timeout", a gate carries adapters and spec`},
		"a client block beside adapters":  {"client", block, `reading layout.gate: it carries key "client", a gate carries adapters and spec`},
		"the field at its old place":      {"field", "secret", `reading layout.gate: it carries key "field", a gate carries adapters and spec`},
		"an unknown setting":              {"spec", map[string]interface{}{"client": block, "timeout": "2s"}, `reading layout.gate: its spec holds the setting "timeout", the settings of a gate are secret and client`},
		"an empty spec":                   {"spec", map[string]interface{}{}, "reading layout.gate: its spec is an object that holds secret or client, not map[]"},
		"a spec that is a text":           {"spec", "client", "reading layout.gate: its spec is an object that holds secret or client, not client"},
		"a client setting with no value":  {"spec", map[string]interface{}{"client": nil}, "reading layout.gate: its setting client is an object, not <nil>"},
		"a secret setting that is a text": {"spec", map[string]interface{}{"secret": "secret"}, "reading layout.gate: its setting secret is an object, not secret"},
		"a secret with an unknown key":    {"spec", map[string]interface{}{"secret": map[string]interface{}{"field": "secret", "length": 4}}, `reading layout.gate: its setting secret holds the key "length", the only key is field`},
		"a secret field that is a number": {"spec", map[string]interface{}{"secret": map[string]interface{}{"field": 4}}, "reading layout.gate: its setting secret names field 4, which is not a property name"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NewHandlers().Generate(context.Background(), gatedInput(t.TempDir(), map[string]interface{}{
				"adapters": []interface{}{"secret"}, "spec": map[string]interface{}{"secret": map[string]interface{}{"field": "secret"}}, tc.key: tc.value,
			}))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal naming %q, got %v", tc.want, err)
			}
		})
	}
}

func TestASecretGateReadsItsFieldBelowTheNameOfItsAdapter(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Cargo.toml"), []byte("[dependencies]\naws-lc-rs = \"1\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := NewHandlers().Generate(context.Background(), gatedInput(root, map[string]interface{}{
		"adapters": []interface{}{"secret"},
		"spec":     map[string]interface{}{"secret": map[string]interface{}{"field": "secret"}},
	}))
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range out.Files {
		if f.Path == "adapter/zz_generated_combat_datagram_session_gate_secret.rs" && strings.Contains(f.Content, "verify_slices_are_equal(request.secret.as_bytes(), self.secret.as_bytes())") {
			return
		}
	}

	t.Fatal("the secret gate adapter never compares the field that the spec names")
}

func TestAClientGateReadsTheClientPortFromTheManifestOfASiblingCell(t *testing.T) {
	src := t.TempDir()

	files, err := grpcrust.Generate([]byte(worldProto), grpcrust.Options{Service: "songe-combat", Cell: "world_client", Side: grpcrust.SideClient})
	if err != nil {
		t.Fatalf("generating the world client cell: %v", err)
	}

	for _, f := range files {
		if f.Path != cellmanifest.FileName {
			continue
		}

		if err := os.MkdirAll(filepath.Join(src, "world_client"), 0o755); err != nil {
			t.Fatalf("making the world client cell: %v", err)
		}

		if err := os.WriteFile(filepath.Join(src, "world_client", f.Path), []byte(f.Content), 0o644); err != nil {
			t.Fatalf("writing the world client manifest: %v", err)
		}
	}

	out, err := NewHandlers().Generate(context.Background(), gatedInput(filepath.Join(src, "udp"), map[string]interface{}{
		"adapters": []interface{}{"client"},
		"spec": map[string]interface{}{"client": map[string]interface{}{
			"port":    "WorldClient",
			"rpc":     "VerifyAdmission",
			"request": map[string]interface{}{"secret": "secret"},
		}},
	}))
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range out.Files {
		if f.Path == "adapter/zz_generated_combat_datagram_session_gate_client.rs" {
			return
		}
	}

	t.Fatal("the client gate adapter was never answered")
}

func TestTheEngineFillsTheUdpRustCellOnly(t *testing.T) {
	generate := NewHandlers().Generate

	if _, err := generate(context.Background(), GenerateInput{Name: "svc", Kind: "hexagonal", ProtoSpec: smallProto}); err == nil {
		t.Error("the hexagonal kind must be refused")
	}

	if _, err := generate(context.Background(), GenerateInput{Name: "svc", Kind: "udp", Language: "go", ProtoSpec: smallProto}); err == nil {
		t.Error("the go language must be refused")
	}

	out, err := generate(context.Background(), GenerateInput{Name: "svc", Kind: "udp", Language: "rust", ProtoSpec: smallProto})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	if len(out.Files) == 0 {
		t.Fatal("no files answered")
	}
}

func TestTheAnswerDeclaresThatItCarriesACellManifest(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "svc", Kind: "udp", ProtoSpec: smallProto,
	})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	if !out.Manifest {
		t.Error("the answer does not declare a manifest")
	}

	for _, f := range out.Files {
		if f.Path == "zz_generated_cell.yaml" {
			return
		}
	}

	t.Fatal("no cell manifest was answered")
}

func TestEveryAnsweredPathStaysInsideTheCellDirectory(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "svc", Kind: "udp", ProtoSpec: smallProto,
	})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range out.Files {
		if strings.HasPrefix(f.Path, "..") || strings.HasPrefix(f.Path, "/") {
			t.Errorf("%s reaches above the cell directory", f.Path)
		}
	}
}

func TestTheLayoutCellNamesTheModuleTheCrateMounts(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "svc", Kind: "udp", ProtoSpec: smallProto,
		Layout: map[string]interface{}{"cell": "datagram"},
	})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range out.Files {
		if f.Path != "zz_generated_cell.yaml" {
			continue
		}

		if !strings.Contains(f.Content, "cell: datagram") {
			t.Fatalf("the manifest does not name the cell\n%s", f.Content)
		}

		return
	}

	t.Fatal("no cell manifest was answered")
}
