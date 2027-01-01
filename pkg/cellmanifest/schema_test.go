// Copyright 2026 Alexandre Mahdhaoui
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

package cellmanifest_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/google/jsonschema-go/jsonschema"
	"sigs.k8s.io/yaml"
)

func resolvedSchema(t *testing.T) *jsonschema.Resolved {
	t.Helper()

	var s jsonschema.Schema
	if err := json.Unmarshal(cellmanifest.Schema(), &s); err != nil {
		t.Fatalf("unmarshalling the embedded schema returned %v", err)
	}

	resolved, err := s.Resolve(nil)
	if err != nil {
		t.Fatalf("resolving the embedded schema returned %v", err)
	}

	return resolved
}

func instanceOf(t *testing.T, manifestYAML string) any {
	t.Helper()

	asJSON, err := yaml.YAMLToJSON([]byte(manifestYAML))
	if err != nil {
		t.Fatalf("converting the manifest to json returned %v", err)
	}

	var instance any
	if err := json.Unmarshal(asJSON, &instance); err != nil {
		t.Fatalf("unmarshalling the manifest returned %v", err)
	}

	return instance
}

func TestTheEmbeddedSchemaDeclaresDraft2020Twelve(t *testing.T) {
	t.Parallel()

	var s jsonschema.Schema
	if err := json.Unmarshal(cellmanifest.Schema(), &s); err != nil {
		t.Fatalf("unmarshalling the embedded schema returned %v", err)
	}

	want := "https://json-schema.org/draft/2020-12/schema"
	if s.Schema != want {
		t.Fatalf("got %q, want %q", s.Schema, want)
	}
}

func TestTheSchemaDeclaresExactlyTheKeysOfEveryGoType(t *testing.T) {
	t.Parallel()

	var s jsonschema.Schema
	if err := json.Unmarshal(cellmanifest.Schema(), &s); err != nil {
		t.Fatalf("unmarshalling the embedded schema returned %v", err)
	}

	for name, value := range map[string]any{
		"provides":    cellmanifest.Provides{},
		"driver":      cellmanifest.Driver{},
		"adapter":     cellmanifest.Adapter{},
		"port":        cellmanifest.Port{},
		"rpc":         cellmanifest.Rpc{},
		"message":     cellmanifest.Message{},
		"field":       cellmanifest.Field{},
		"configField": cellmanifest.ConfigField{},
		"tool":        cellmanifest.Tool{},
		"command":     cellmanifest.Command{},
		"formatting":  cellmanifest.Formatting{},
		"column":      cellmanifest.Column{},
	} {
		var want []string

		for _, field := range reflect.VisibleFields(reflect.TypeOf(value)) {
			if key, _, _ := strings.Cut(field.Tag.Get("json"), ","); key != "-" {
				want = append(want, key)
			}
		}

		got := slices.Sorted(maps.Keys(s.Defs[name].Properties))
		if slices.Sort(want); !slices.Equal(got, want) {
			t.Errorf("%s: the schema declares %v and the Go type declares %v", name, got, want)
		}
	}
}

func TestSchemaReturnsACopyTheCallerCannotCorrupt(t *testing.T) {
	t.Parallel()

	first := cellmanifest.Schema()
	first[0] = 'x'

	second := cellmanifest.Schema()
	if second[0] != '{' {
		t.Fatalf("got first byte %q, want %q", second[0], '{')
	}
}

func TestTheSchemaAcceptsAManifestTheContractAllows(t *testing.T) {
	t.Parallel()

	resolved := resolvedSchema(t)

	cases := []struct {
		name         string
		manifestYAML string
	}{
		{
			name:         "the grpc cell example validates against the schema",
			manifestYAML: grpcCellExample,
		},
		{
			name:         "a cell that provides nothing validates against the schema",
			manifestYAML: "version: \"1\"\ncell: udp\ngenerator: udp-rust\n",
		},
		{
			name: "a driver with protocol TCP validates against the schema",
			manifestYAML: "version: \"1\"\ncell: rest\ngenerator: rest-rust\n" +
				"provides:\n  drivers:\n    - name: rest\n      type: HttpDriver\n" +
				"      module: rest::driver::http_driver\n      protocol: TCP\n      calls:\n        - Greeting.greet\n",
		},
		{
			name: "a driver with protocol UDP validates against the schema",
			manifestYAML: "version: \"1\"\ncell: udp\ngenerator: udp-rust\n" +
				"provides:\n  drivers:\n    - name: udp\n      type: HelloDatagramUdpDriver\n" +
				"      module: udp::driver::hello_datagram_udp_driver\n      protocol: UDP\n      calls:\n        - Hello.greet\n",
		},
		{
			name: "a driver with the command lsp validates against the schema",
			manifestYAML: "version: \"1\"\ncell: lsp\ngenerator: lsp-rust\n" +
				"provides:\n  drivers:\n    - name: lsp\n      type: LspDriver\n" +
				"      module: driver::lsp\n      command: lsp\n      calls:\n        - Menu.checkDocument\n",
		},
		{
			name: "a driver with a screen validates against the schema",
			manifestYAML: "version: \"1\"\ncell: tui\ngenerator: tui-rust\n" +
				"provides:\n  drivers:\n    - name: tui\n      type: TuiDriver\n" +
				"      module: driver::tui\n      calls:\n        - Machine.setup\n        - Setup.begin\n" +
				"      screen:\n        command: setup\n        start: Setup.begin\n        apply: Machine.setup\n        directories:\n          - homeDir\n",
		},
		{
			name: "a build script under a directory of the cell validates against the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"buildScript: build/zz_generated_build.rs\n",
		},
		{
			name: "a config field with every key validates against the schema",
			manifestYAML: "version: \"1\"\ncell: rest\ngenerator: rest-rust-axum\n" +
				"provides:\n  adapters:\n    - name: greeting_sqlite\n      type: GreetingSqliteStore\n" +
				"      module: adapter::greeting_sqlite\n      implements: GreetingStore\n" +
				"      config:\n        path:\n          type: string\n          required: true\n" +
				"          default: ./greeting.db\n          description: where the store file lives\n" +
				"        timeout:\n          type: duration\n" +
				"        retries:\n          type: integer\n" +
				"        strict:\n          type: boolean\n",
		},
		{
			name:         "a config field marked secret true validates against the schema",
			manifestYAML: secretFieldManifest("true"),
		},
		{
			name:         "a config field marked secret false validates against the schema",
			manifestYAML: secretFieldManifest("false"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if err := resolved.Validate(instanceOf(t, tc.manifestYAML)); err != nil {
				t.Fatalf("validating against the schema returned %v", err)
			}
		})
	}
}

func secretFieldManifest(secret string) string {
	return "version: \"1\"\ncell: rest\ngenerator: rest-rust\n" +
		"provides:\n  adapters:\n    - name: quiet\n      type: QuietStore\n" +
		"      module: adapter::quiet\n      implements: GreetingStore\n" +
		"      config:\n        token:\n          type: string\n          secret: " + secret + "\n"
}

func TestTheSchemaRefusesAManifestTheContractForbids(t *testing.T) {
	t.Parallel()

	resolved := resolvedSchema(t)

	cases := []struct {
		name         string
		manifestYAML string
		named        string
	}{
		{
			name:         "a config field marked secret with the string yes fails the schema naming secret",
			manifestYAML: secretFieldManifest(`"yes"`),
			named:        "secret",
		},
		{
			name:         "a config field marked secret with the integer one fails the schema naming secret",
			manifestYAML: secretFieldManifest("1"),
			named:        "secret",
		},
		{
			name: "a config field type outside the list fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  adapters:\n    - name: hello_grpc_client\n      type: HelloGrpcClient\n" +
				"      module: grpc::adapter::hello_grpc_client\n" +
				"      implements: HelloClient\n      config:\n        addr:\n          type: float\n",
			named: `/$defs/configField/properties/type: enum: float does not equal any of`,
		},
		{
			name: "a driver that lists adapter ports fails the schema naming ports",
			manifestYAML: "version: \"1\"\ncell: rest\ngenerator: rest-rust\n" +
				"provides:\n  drivers:\n    - name: rest\n      type: HttpDriver\n" +
				"      module: rest::driver::http_driver\n      calls:\n        - Token.show\n      ports:\n        - TicketVerifier\n",
			named: `unexpected additional properties ["ports"]`,
		},
		{
			name: "a driver with protocol http fails the schema",
			manifestYAML: "version: \"1\"\ncell: rest\ngenerator: rest-rust\n" +
				"provides:\n  drivers:\n    - name: rest\n      type: HttpDriver\n" +
				"      module: rest::driver::http_driver\n      protocol: http\n      calls:\n        - Greeting.greet\n",
			named: `/$defs/driver/properties/protocol: enum: http does not equal any of`,
		},
		{
			name: "a driver with the command serve fails the schema",
			manifestYAML: "version: \"1\"\ncell: lsp\ngenerator: lsp-rust\n" +
				"provides:\n  drivers:\n    - name: lsp\n      type: LspDriver\n" +
				"      module: driver::lsp\n      command: serve\n      calls:\n        - Menu.checkDocument\n",
			named: `/$defs/driver/properties/command: enum: serve does not equal any of`,
		},
		{
			name:         "a manifest with no cell name fails the schema",
			manifestYAML: "version: \"1\"\ngenerator: grpc-rust-tonic\n",
			named:        `required: missing properties: ["cell"]`,
		},
		{
			name:         "a manifest with no version fails the schema",
			manifestYAML: "cell: grpc\ngenerator: grpc-rust-tonic\n",
			named:        `required: missing properties: ["version"]`,
		},
		{
			name:         "a version other than one fails the schema",
			manifestYAML: "version: \"2\"\ncell: grpc\ngenerator: grpc-rust-tonic\n",
			named:        `/properties/version: const: 2 does not equal 1`,
		},
		{
			name:         "a build script that leaves the cell fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\nbuildScript: ../zz_generated_build.rs\n",
			named:        `/$defs/buildScript: pattern: "../zz_generated_build.rs" does not match`,
		},
		{
			name:         "a build script whose name is not generated fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\nbuildScript: build.rs\n",
			named:        `/$defs/buildScript: pattern: "build.rs" does not match`,
		},
		{
			name:         "a cell name that is not snake case fails the schema",
			manifestYAML: "version: \"1\"\ncell: GrpcCell\ngenerator: grpc-rust-tonic\n",
			named:        `/properties/cell: validating /$defs/snakeName: pattern: "GrpcCell"`,
		},
		{
			name: "a driver with an empty list of calls fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  drivers:\n    - name: grpc\n      type: HelloGrpcDriver\n" +
				"      module: grpc::driver::hello_grpc_driver\n      calls: []\n",
			named: `/$defs/driver/properties/calls: minItems: array length 0 is less than 1`,
		},
		{
			name: "a driver without calls fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  drivers:\n    - name: grpc\n      type: HelloGrpcDriver\n" +
				"      module: grpc::driver::hello_grpc_driver\n",
			named: `/$defs/driver: required: missing properties: ["calls"]`,
		},
		{
			name: "an adapter that implements no port fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  adapters:\n    - name: hello_grpc_client\n      type: HelloGrpcClient\n" +
				"      module: grpc::adapter::hello_grpc_client\n",
			named: `/$defs/adapter: required: missing properties: ["implements"]`,
		},
		{
			name: "a driver with no module fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  drivers:\n    - name: grpc\n      type: HelloGrpcDriver\n" +
				"      calls:\n        - Hello.greet\n",
			named: `/$defs/driver: required: missing properties: ["module"]`,
		},
		{
			name: "an adapter with no module fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  adapters:\n    - name: hello_grpc_client\n      type: HelloGrpcClient\n" +
				"      implements: HelloClient\n",
			named: `/$defs/adapter: required: missing properties: ["module"]`,
		},
		{
			name: "a cell that provides a controller fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  controllers:\n    - trait: HelloController\n",
			named: `unexpected additional properties ["controllers"]`,
		},
		{
			name:         "a cell that lists the ports it requires fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\nrequires:\n  ports: []\n",
			named:        `unexpected additional properties ["requires"]`,
		},
		{
			name: "a port with no module fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  ports:\n    - trait: GreetingStore\n",
			named: `/$defs/port: required: missing properties: ["module"]`,
		},
		{
			name: "a module that is not a double colon path fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  ports:\n    - trait: GreetingStore\n      module: rest/port/greeting_store\n",
			named: `/$defs/port/properties/module: validating /$defs/modulePath: pattern: "rest/port/greeting_store"`,
		},
		{
			name:         "an unknown top level key fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\nprovide: {}\n",
			named:        `unexpected additional properties ["provide"]`,
		},
		{
			name: "a driver name that is not snake case fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  drivers:\n    - name: GrpcDriver\n      type: HelloGrpcDriver\n" +
				"      module: grpc::driver::hello_grpc_driver\n      calls:\n        - Hello.greet\n",
			named: `/$defs/driver/properties/name: validating /$defs/snakeName: pattern: "GrpcDriver"`,
		},
		{
			name: "a call without a method fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  drivers:\n    - name: grpc\n      type: HelloGrpcDriver\n" +
				"      module: grpc::driver::hello_grpc_driver\n      calls:\n        - HelloController\n",
			named: `/$defs/driver/properties/calls/items: validating /$defs/call: pattern: "HelloController"`,
		},
		{
			name: "an adapter name that is not snake case fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  adapters:\n    - name: HelloGrpcClient\n      type: HelloGrpcClient\n" +
				"      module: grpc::adapter::hello_grpc_client\n      implements: HelloClient\n",
			named: `/$defs/adapter/properties/name: validating /$defs/snakeName: pattern: "HelloGrpcClient"`,
		},
		{
			name: "a port an adapter implements that is not a Rust ident fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  adapters:\n    - name: hello_grpc_client\n      type: HelloGrpcClient\n" +
				"      module: grpc::adapter::hello_grpc_client\n      implements: hello-client\n",
			named: `/$defs/adapter/properties/implements: validating /$defs/rustIdent: pattern: "hello-client"`,
		},
		{
			name: "a driver type that is not a Rust ident fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  drivers:\n    - name: grpc\n      type: hello-grpc-driver\n" +
				"      module: grpc::driver::hello_grpc_driver\n      calls:\n        - Hello.greet\n",
			named: `/$defs/driver/properties/type: validating /$defs/rustIdent: pattern: "hello-grpc-driver"`,
		},
		{
			name: "an adapter type that is not a Rust ident fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  adapters:\n    - name: hello_grpc_client\n      type: hello-grpc-client\n" +
				"      module: grpc::adapter::hello_grpc_client\n      implements: HelloClient\n",
			named: `/$defs/adapter/properties/type: validating /$defs/rustIdent: pattern: "hello-grpc-client"`,
		},
		{
			name: "a port trait that is not a Rust ident fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  ports:\n    - trait: greeting-store\n      module: rest::port::greeting_store\n",
			named: `/$defs/port/properties/trait: validating /$defs/rustIdent: pattern: "greeting-store"`,
		},
		{
			name: "a port an adapter consumes that is not a Rust ident fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  adapters:\n    - name: hello_grpc_client\n      type: HelloGrpcClient\n" +
				"      module: grpc::adapter::hello_grpc_client\n      implements: HelloClient\n" +
				"      ports:\n        - greeting-store\n",
			named: `/$defs/adapter/properties/ports: validating /$defs/traitList: ` +
				`validating /$defs/traitList/items: validating /$defs/rustIdent: pattern: "greeting-store"`,
		},
		{
			name: "a config field name that is not snake case fails the schema",
			manifestYAML: "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n" +
				"provides:\n  adapters:\n    - name: hello_grpc_client\n      type: HelloGrpcClient\n" +
				"      module: grpc::adapter::hello_grpc_client\n      implements: HelloClient\n" +
				"      config:\n        Addr:\n          type: string\n",
			named: `/$defs/config/propertyNames: validating /$defs/snakeName: pattern: "Addr"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := resolved.Validate(instanceOf(t, tc.manifestYAML))
			if err == nil {
				t.Fatalf("validating against the schema returned no error")
			}

			if tc.named == "" {
				t.Fatalf("the case names no text the refusal must carry, the schema returned %q", err.Error())
			}

			if !strings.Contains(err.Error(), tc.named) {
				t.Fatalf("got %q, want it to name %q", err.Error(), tc.named)
			}
		})
	}
}

func clientPortManifest(rpcExtra string) string {
	return "version: \"1\"\ncell: world_client\ngenerator: grpc-rust-tonic\n" +
		"provides:\n  ports:\n    - trait: WorldClient\n      module: world_client::port::world_client\n" +
		"      rpcs:\n        - name: VerifyAdmission\n" + rpcExtra +
		"          request:\n            type: VerifyAdmissionRequest\n            module: world_client::types::world_messages\n" +
		"            fields:\n              - name: secret\n                number: 1\n                kind: scalar\n                scalar: string\n" +
		"          reply:\n            type: VerifyAdmissionReply\n            module: world_client::types::world_messages\n" +
		"            fields:\n              - name: place\n                number: 2\n                kind: message\n                message: Place\n" +
		"              - name: tags\n                number: 3\n                kind: scalar\n                repeated: true\n                scalar: string\n"
}

func TestTheSchemaAndParseAcceptAClientPortWithItsRpcsAndBothRefuseAnUnknownKeyInsideAnRpc(t *testing.T) {
	t.Parallel()

	resolved := resolvedSchema(t)

	accepted := clientPortManifest("")

	if err := resolved.Validate(instanceOf(t, accepted)); err != nil {
		t.Fatalf("validating a client port with rpcs returned %v", err)
	}

	m, err := cellmanifest.Parse([]byte(accepted))
	if err != nil {
		t.Fatalf("parsing a client port with rpcs returned %v", err)
	}

	if rpc, served := m.Provides.Ports[0].Rpc("VerifyAdmission"); !served || rpc.Reply.Fields[1].Name != "tags" || !rpc.Reply.Fields[1].Repeated {
		t.Fatalf("the parsed port lost its rpc, got %+v", m.Provides.Ports[0])
	}

	refused := clientPortManifest("          retries: 3\n")

	if err := resolved.Validate(instanceOf(t, refused)); err == nil || !strings.Contains(err.Error(), "retries") {
		t.Fatalf("the schema did not refuse the unknown key retries inside an rpc by name: %v", err)
	}

	if _, err := cellmanifest.Parse([]byte(refused)); err == nil || !strings.Contains(err.Error(), "retries") {
		t.Fatalf("parse did not refuse the unknown key retries inside an rpc by name: %v", err)
	}
}

func writtenManifest(t *testing.T, m cellmanifest.Manifest) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), cellmanifest.FileName)

	if err := cellmanifest.Write(path, m); err != nil {
		t.Fatalf("writing the manifest returned %v", err)
	}

	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the written manifest returned %v", err)
	}

	return string(written)
}

func TestWhatWriteProducesStillValidatesAgainstTheSchema(t *testing.T) {
	t.Parallel()

	written := writtenManifest(t, exampleManifest())

	body := strings.SplitN(written, "\n", 2)[1]

	if err := resolvedSchema(t).Validate(instanceOf(t, body)); err != nil {
		t.Fatalf("validating the written manifest returned %v", err)
	}
}

func TestAManifestWithNilSlicesStillValidatesAgainstTheSchema(t *testing.T) {
	t.Parallel()

	m := exampleManifest()
	m.Provides.Ports = nil
	m.Provides.Adapters = nil

	written := writtenManifest(t, m)

	if strings.Contains(written, "null") {
		t.Fatalf("got %q, want no null in the written manifest", written)
	}

	body := strings.SplitN(written, "\n", 2)[1]

	if err := resolvedSchema(t).Validate(instanceOf(t, body)); err != nil {
		t.Fatalf("validating a manifest written from nil slices returned %v", err)
	}

	back, err := cellmanifest.Parse([]byte(body))
	if err != nil {
		t.Fatalf("parsing back a manifest written from nil slices returned %v", err)
	}

	if len(back.Provides.Ports) != 0 || len(back.Provides.Adapters) != 0 {
		t.Fatalf("got %+v, want no port and no adapter", back)
	}
}

const nullCaseHeader = "version: \"1\"\ncell: grpc\ngenerator: grpc-rust-tonic\n"

func TestParseAndTheSchemaBothRefuseAnExplicitNull(t *testing.T) {
	t.Parallel()

	resolved := resolvedSchema(t)

	cases := []struct {
		name         string
		manifestYAML string
		message      string
	}{
		{
			name:         "a provides key with no value is refused",
			manifestYAML: nullCaseHeader + "provides:\n",
			message:      `key "provides" is null, write an empty map`,
		},
		{
			name:         "a provided drivers key with no value is refused",
			manifestYAML: nullCaseHeader + "provides:\n  drivers:\n",
			message:      `key "provides.drivers" is null, write an empty list`,
		},
		{
			name:         "a provided adapters key with no value is refused",
			manifestYAML: nullCaseHeader + "provides:\n  adapters:\n",
			message:      `key "provides.adapters" is null, write an empty list`,
		},
		{
			name:         "a provided ports key with no value is refused",
			manifestYAML: nullCaseHeader + "provides:\n  ports:\n",
			message:      `key "provides.ports" is null, write an empty list`,
		},
		{
			name: "a driver calls key with no value is refused",
			manifestYAML: nullCaseHeader +
				"provides:\n  drivers:\n    - name: grpc\n      type: HelloGrpcDriver\n" +
				"      module: grpc::driver::hello_grpc_driver\n      calls:\n",
			message: `key "provides.drivers[0].calls" is null, write an empty list`,
		},
		{
			name: "a driver config key with no value is refused",
			manifestYAML: nullCaseHeader +
				"provides:\n  drivers:\n    - name: grpc\n      type: HelloGrpcDriver\n" +
				"      module: grpc::driver::hello_grpc_driver\n      calls:\n        - Hello.greet\n" +
				"      config:\n",
			message: `key "provides.drivers[0].config" is null, write an empty map`,
		},
		{
			name: "a driver config field with no value is refused",
			manifestYAML: nullCaseHeader +
				"provides:\n  drivers:\n    - name: grpc\n      type: HelloGrpcDriver\n" +
				"      module: grpc::driver::hello_grpc_driver\n      calls:\n        - Hello.greet\n" +
				"      config:\n        addr:\n",
			message: `key "provides.drivers[0].config.addr" is null, write an empty map`,
		},
		{
			name: "an adapter config key with no value is refused",
			manifestYAML: nullCaseHeader +
				"provides:\n  adapters:\n    - name: hello_grpc_client\n      type: HelloGrpcClient\n" +
				"      module: grpc::adapter::hello_grpc_client\n      implements: HelloClient\n" +
				"      config:\n",
			message: `key "provides.adapters[0].config" is null, write an empty map`,
		},
		{
			name: "a driver config field required key with no value is refused",
			manifestYAML: nullCaseHeader +
				"provides:\n  drivers:\n    - name: grpc\n      type: HelloGrpcDriver\n" +
				"      module: grpc::driver::hello_grpc_driver\n      calls:\n        - Hello.greet\n" +
				"      config:\n        addr:\n          type: string\n          required:\n",
			message: `key "provides.drivers[0].config.addr.required" is null, write a value`,
		},
		{
			name: "an adapter config field description key with no value is refused",
			manifestYAML: nullCaseHeader +
				"provides:\n  adapters:\n    - name: hello_grpc_client\n      type: HelloGrpcClient\n" +
				"      module: grpc::adapter::hello_grpc_client\n      implements: HelloClient\n" +
				"      config:\n        addr:\n          type: string\n          description:\n",
			message: `key "provides.adapters[0].config.addr.description" is null, write a value`,
		},
		{
			name:         "a cell key with no value is refused",
			manifestYAML: "version: \"1\"\ncell:\ngenerator: grpc-rust-tonic\n",
			message:      `key "cell" is null, write a value`,
		},
		{
			name: "an adapter ports key with no value is refused",
			manifestYAML: nullCaseHeader +
				"provides:\n  adapters:\n    - name: hello_grpc_client\n      type: HelloGrpcClient\n" +
				"      module: grpc::adapter::hello_grpc_client\n      implements: HelloClient\n" +
				"      ports:\n",
			message: `key "provides.adapters[0].ports" is null, write an empty list`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := cellmanifest.Parse([]byte(tc.manifestYAML))
			if err == nil {
				t.Fatalf("parsing %q returned no error", tc.manifestYAML)
			}

			want := "parsing cell manifest: " + tc.message
			if err.Error() != want {
				t.Fatalf("got %q, want %q", err.Error(), want)
			}

			if err := resolved.Validate(instanceOf(t, tc.manifestYAML)); err == nil {
				t.Fatalf("validating %q against the schema returned no error", tc.manifestYAML)
			}
		})
	}
}

func TestParseAndTheSchemaBothAcceptAConfigFieldDefaultWithNoValue(t *testing.T) {
	t.Parallel()

	manifestYAML := nullCaseHeader +
		"provides:\n  adapters:\n    - name: hello_grpc_client\n      type: HelloGrpcClient\n" +
		"      module: grpc::adapter::hello_grpc_client\n      implements: HelloClient\n" +
		"      config:\n        addr:\n          type: string\n          default:\n"

	if _, err := cellmanifest.Parse([]byte(manifestYAML)); err != nil {
		t.Fatalf("parsing a config field with a null default returned %v", err)
	}

	if err := resolvedSchema(t).Validate(instanceOf(t, manifestYAML)); err != nil {
		t.Fatalf("validating a config field with a null default returned %v", err)
	}
}

func TestMarshalLeavesTheManifestItWasGivenAlone(t *testing.T) {
	t.Parallel()

	m := exampleManifest()

	if _, err := cellmanifest.Marshal(m); err != nil {
		t.Fatalf("marshalling the example returned %v", err)
	}

	if !reflect.DeepEqual(m, exampleManifest()) {
		t.Fatalf("got %+v, want the example without a change", m)
	}
}
