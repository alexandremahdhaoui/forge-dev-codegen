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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const grpcCellExample = `version: "1"
cell: grpc
generator: grpc-rust-tonic
buildScript: zz_generated_build.rs
provides:
  drivers:
    - name: grpc
      type: HelloGrpcDriver
      module: grpc::driver::hello_grpc_driver
      calls:
        - Hello.greet
      config:
        addr:
          type: string
          default: "127.0.0.1:0"
  adapters:
    - name: hello_grpc_client
      type: HelloGrpcClient
      module: grpc::adapter::hello_grpc_client
      implements: HelloClient
      config:
        addr:
          type: string
          required: true
  ports:
    - trait: GreetingStore
      module: rest::port::greeting_store
`

func exampleManifest() cellmanifest.Manifest {
	return cellmanifest.Manifest{
		Version:     cellmanifest.Version,
		Cell:        "grpc",
		Generator:   "grpc-rust-tonic",
		BuildScript: "zz_generated_build.rs",
		Provides: cellmanifest.Provides{
			Drivers: []cellmanifest.Driver{{
				Name:   "grpc",
				Type:   "HelloGrpcDriver",
				Module: "grpc::driver::hello_grpc_driver",
				Calls:  []string{"Hello.greet"},
				Config: map[string]cellmanifest.ConfigField{
					"addr": {Type: cellmanifest.FieldTypeString, Default: "127.0.0.1:0"},
				},
			}},
			Adapters: []cellmanifest.Adapter{{
				Name:       "hello_grpc_client",
				Type:       "HelloGrpcClient",
				Module:     "grpc::adapter::hello_grpc_client",
				Implements: "HelloClient",
				Config: map[string]cellmanifest.ConfigField{
					"addr": {Type: cellmanifest.FieldTypeString, Required: true},
				},
			}},
			Ports: []cellmanifest.Port{{
				Trait:  "GreetingStore",
				Module: "rest::port::greeting_store",
			}},
		},
	}
}

func TestParseReadsEveryFieldOfTheGrpcCellExample(t *testing.T) {
	t.Parallel()

	m, err := cellmanifest.Parse([]byte(grpcCellExample))
	if err != nil {
		t.Fatalf("parsing the example returned %v", err)
	}

	cases := []struct {
		name string
		got  any
		want any
	}{
		{"the version is one", m.Version, "1"},
		{"the cell name is grpc", m.Cell, "grpc"},
		{"the generator is grpc-rust-tonic", m.Generator, "grpc-rust-tonic"},
		{"the build script is the generated one beside the cell", m.BuildScript, "zz_generated_build.rs"},
		{"one driver is provided", len(m.Provides.Drivers), 1},
		{"the driver type is HelloGrpcDriver", m.Provides.Drivers[0].Type, "HelloGrpcDriver"},
		{
			"the driver module is the hello grpc driver path",
			m.Provides.Drivers[0].Module,
			"grpc::driver::hello_grpc_driver",
		},
		{"the driver calls greet of the controller Hello", m.Provides.Drivers[0].Calls[0], "Hello.greet"},
		{"the driver addr field is a string", m.Provides.Drivers[0].Config["addr"].Type, "string"},
		{
			"the driver addr field defaults to the loopback address",
			m.Provides.Drivers[0].Config["addr"].Default,
			"127.0.0.1:0",
		},
		{"one adapter is provided", len(m.Provides.Adapters), 1},
		{"the adapter implements HelloClient", m.Provides.Adapters[0].Implements, "HelloClient"},
		{"the adapter addr field is required", m.Provides.Adapters[0].Config["addr"].Required, true},
		{"one port is provided", len(m.Provides.Ports), 1},
		{"the port trait is GreetingStore", m.Provides.Ports[0].Trait, "GreetingStore"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if tc.got != tc.want {
				t.Fatalf("got %v, want %v", tc.got, tc.want)
			}
		})
	}
}

func TestParseRefusesAManifestItCannotTrust(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		yaml    string
		message string
	}{
		{
			name:    "a manifest with an unknown field is refused",
			yaml:    "cell: grpc\ngenerator: g\nprovide: {}\n",
			message: "parsing cell manifest",
		},
		{
			name:    "a driver that lists adapter ports is refused",
			yaml:    "version: \"1\"\ncell: rest\ngenerator: g\nprovides:\n  drivers:\n    - name: rest\n      type: HttpDriver\n      module: rest::driver::http_driver\n      calls:\n        - Token.show\n      ports:\n        - TicketVerifier\n",
			message: `unknown field "ports"`,
		},
		{
			name:    "a cell that provides a controller is refused",
			yaml:    "version: \"1\"\ncell: rest\ngenerator: g\nprovides:\n  controllers:\n    - trait: GreetingController\n",
			message: `unknown field "controllers"`,
		},
		{
			name:    "a cell that lists the ports it requires is refused",
			yaml:    "version: \"1\"\ncell: rest\ngenerator: g\nrequires:\n  ports: []\n",
			message: `unknown field "requires"`,
		},
		{
			name:    "a manifest that is not yaml is refused",
			yaml:    "\tnot yaml at all\n",
			message: "parsing cell manifest",
		},
		{
			name:    "a manifest with no cell name is refused",
			yaml:    "generator: g\n",
			message: "cell name is empty",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := cellmanifest.Parse([]byte(tc.yaml))
			if err == nil {
				t.Fatalf("parsing %q returned no error", tc.yaml)
			}

			if !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("got %q, want it to contain %q", err.Error(), tc.message)
			}
		})
	}
}

func TestValidateNamesTheThingItRefuses(t *testing.T) {
	t.Parallel()

	badFieldType := exampleManifest()
	badFieldType.Provides.Drivers[0].Config["addr"] = cellmanifest.ConfigField{Type: "float"}

	noCell := exampleManifest()
	noCell.Cell = ""

	noGenerator := exampleManifest()
	noGenerator.Generator = ""

	driverWithoutACall := exampleManifest()
	driverWithoutACall.Provides.Drivers[0].Calls = nil

	driverWithABadCall := exampleManifest()
	driverWithABadCall.Provides.Drivers[0].Calls = []string{"openChat"}

	serverWithParameters := exampleManifest()
	serverWithParameters.Provides.Drivers[0].Parameters = []string{"shops"}

	driverWithAnUnknownProtocol := exampleManifest()
	driverWithAnUnknownProtocol.Provides.Drivers[0].Protocol = "http"

	driverWithAnUnknownCommand := exampleManifest()
	driverWithAnUnknownCommand.Provides.Drivers[0].Command = "serve"

	aCall := exampleManifest().Provides.Drivers[0].Calls[0]

	screenWithABadCommand := exampleManifest()
	screenWithABadCommand.Provides.Drivers[0].Screen = &cellmanifest.Screen{Command: "Set Up", Start: aCall}

	screenWithAnUnknownStart := exampleManifest()
	screenWithAnUnknownStart.Provides.Drivers[0].Screen = &cellmanifest.Screen{Command: "setup", Start: "Setup.begin"}

	screenWithAnUnknownApply := exampleManifest()
	screenWithAnUnknownApply.Provides.Drivers[0].Screen = &cellmanifest.Screen{Command: "setup", Start: aCall, Apply: "Machine.setup"}

	driverWithoutName := exampleManifest()
	driverWithoutName.Provides.Drivers[0].Name = ""

	adapterWithoutPort := exampleManifest()
	adapterWithoutPort.Provides.Adapters[0].Implements = ""

	adapterWithoutName := exampleManifest()
	adapterWithoutName.Provides.Adapters[0].Name = ""

	badAdapterFieldType := exampleManifest()
	badAdapterFieldType.Provides.Adapters[0].Config["addr"] = cellmanifest.ConfigField{Type: "port"}

	noVersion := exampleManifest()
	noVersion.Version = ""

	wrongVersion := exampleManifest()
	wrongVersion.Version = "2"

	shoutingCell := exampleManifest()
	shoutingCell.Cell = "GrpcCell"

	driverWithoutType := exampleManifest()
	driverWithoutType.Provides.Drivers[0].Type = ""

	driverWithABadType := exampleManifest()
	driverWithABadType.Provides.Drivers[0].Type = "hello-grpc-driver"

	adapterWithABadPort := exampleManifest()
	adapterWithABadPort.Provides.Adapters[0].Ports = []string{"token-source"}

	adapterConsumingItsOwnPort := exampleManifest()
	adapterConsumingItsOwnPort.Provides.Adapters[0].Ports = []string{adapterConsumingItsOwnPort.Provides.Adapters[0].Implements}

	driverWithoutModule := exampleManifest()
	driverWithoutModule.Provides.Drivers[0].Module = ""

	driverWithABadModule := exampleManifest()
	driverWithABadModule.Provides.Drivers[0].Module = "grpc/driver/hello_grpc_driver"

	adapterWithoutType := exampleManifest()
	adapterWithoutType.Provides.Adapters[0].Type = ""

	adapterWithoutModule := exampleManifest()
	adapterWithoutModule.Provides.Adapters[0].Module = ""

	portWithoutTrait := exampleManifest()
	portWithoutTrait.Provides.Ports[0].Trait = ""

	portWithABadTrait := exampleManifest()
	portWithABadTrait.Provides.Ports[0].Trait = "greeting-store"

	portWithoutModule := exampleManifest()
	portWithoutModule.Provides.Ports[0].Module = ""

	driverWithABadName := exampleManifest()
	driverWithABadName.Provides.Drivers[0].Name = "GrpcDriver"

	adapterWithABadName := exampleManifest()
	adapterWithABadName.Provides.Adapters[0].Name = "HelloGrpcClient"

	adapterWithABadImplements := exampleManifest()
	adapterWithABadImplements.Provides.Adapters[0].Implements = "hello-client"

	configFieldWithABadName := exampleManifest()
	configFieldWithABadName.Provides.Drivers[0].Config["Addr"] = cellmanifest.ConfigField{
		Type: cellmanifest.FieldTypeString,
	}

	secretFieldWithADefault := exampleManifest()
	secretFieldWithADefault.Provides.Drivers[0].Config["token"] = cellmanifest.ConfigField{
		Type:    cellmanifest.FieldTypeString,
		Secret:  true,
		Default: "open",
	}

	secretFieldNotRequired := exampleManifest()
	secretFieldNotRequired.Provides.Drivers[0].Config["token"] = cellmanifest.ConfigField{
		Type:   cellmanifest.FieldTypeString,
		Secret: true,
	}

	secretFieldThatIsNoString := exampleManifest()
	secretFieldThatIsNoString.Provides.Drivers[0].Config["pin"] = cellmanifest.ConfigField{
		Type:     cellmanifest.FieldTypeInteger,
		Secret:   true,
		Required: true,
	}

	requiredAdapterFieldThatIsNoString := exampleManifest()
	requiredAdapterFieldThatIsNoString.Provides.Adapters[0].Config["retries"] = cellmanifest.ConfigField{
		Type:     cellmanifest.FieldTypeInteger,
		Required: true,
	}

	absoluteBuildScript := exampleManifest()
	absoluteBuildScript.BuildScript = "/zz_generated_build.rs"

	escapingBuildScript := exampleManifest()
	escapingBuildScript.BuildScript = "../zz_generated_build.rs"

	uncleanBuildScript := exampleManifest()
	uncleanBuildScript.BuildScript = "./zz_generated_build.rs"

	handWrittenBuildScript := exampleManifest()
	handWrittenBuildScript.BuildScript = "build.rs"

	cases := []struct {
		name     string
		manifest cellmanifest.Manifest
		message  string
	}{
		{
			name:     "a manifest with an empty cell name is refused",
			manifest: noCell,
			message:  "cell name is empty",
		},
		{
			name:     "a port an adapter consumes that is not a Rust ident is refused",
			manifest: adapterWithABadPort,
			message:  `adapter "hello_grpc_client" in cell "grpc" consumes port "token-source" which is not a Rust ident`,
		},
		{
			name:     "an adapter that consumes the port it implements is refused",
			manifest: adapterConsumingItsOwnPort,
			message:  `adapter "hello_grpc_client" in cell "grpc" consumes the port "HelloClient" it implements`,
		},
		{
			name:     "a cell name that is not snake case is refused",
			manifest: shoutingCell,
			message:  `cell name "GrpcCell" is not snake case`,
		},
		{
			name:     "a manifest with no version is refused",
			manifest: noVersion,
			message:  `cell "grpc" declares version "" and the only version is "1"`,
		},
		{
			name:     "a manifest with a version other than one is refused",
			manifest: wrongVersion,
			message:  `cell "grpc" declares version "2" and the only version is "1"`,
		},
		{
			name:     "a manifest with no generator is refused",
			manifest: noGenerator,
			message:  `cell "grpc" names no generator`,
		},
		{
			name:     "an absolute build script path is refused",
			manifest: absoluteBuildScript,
			message:  `cell "grpc" declares build script "/zz_generated_build.rs" which is not a clean path relative to the cell`,
		},
		{
			name:     "a build script path that leaves the cell is refused",
			manifest: escapingBuildScript,
			message:  `cell "grpc" declares build script "../zz_generated_build.rs" which is not a clean path relative to the cell`,
		},
		{
			name:     "a build script path that is not clean is refused",
			manifest: uncleanBuildScript,
			message:  `cell "grpc" declares build script "./zz_generated_build.rs" which is not a clean path relative to the cell`,
		},
		{
			name:     "a build script whose name is not generated is refused",
			manifest: handWrittenBuildScript,
			message:  `cell "grpc" declares build script "build.rs" whose name does not start with "zz_generated"`,
		},
		{
			name:     "a driver with no type is refused",
			manifest: driverWithoutType,
			message:  `driver "grpc" in cell "grpc" names no type`,
		},
		{
			name:     "a driver type that is not a Rust ident is refused",
			manifest: driverWithABadType,
			message:  `driver "grpc" in cell "grpc" has type "hello-grpc-driver" which is not a Rust ident`,
		},
		{
			name:     "a driver with no module is refused",
			manifest: driverWithoutModule,
			message:  `driver "grpc" in cell "grpc" names no module`,
		},
		{
			name:     "a driver module that is not a double colon path is refused",
			manifest: driverWithABadModule,
			message: `driver "grpc" in cell "grpc" has module "grpc/driver/hello_grpc_driver" ` +
				`which is not a :: path`,
		},
		{
			name:     "an adapter with no type is refused",
			manifest: adapterWithoutType,
			message:  `adapter "hello_grpc_client" in cell "grpc" names no type`,
		},
		{
			name:     "an adapter with no module is refused",
			manifest: adapterWithoutModule,
			message:  `adapter "hello_grpc_client" in cell "grpc" names no module`,
		},
		{
			name:     "a port with no trait is refused",
			manifest: portWithoutTrait,
			message:  `cell "grpc" provides a port with no trait`,
		},
		{
			name:     "a port trait that is not a Rust ident is refused",
			manifest: portWithABadTrait,
			message:  `port trait "greeting-store" in cell "grpc" is not a Rust ident`,
		},
		{
			name:     "a port with no module is refused",
			manifest: portWithoutModule,
			message:  `port "GreetingStore" in cell "grpc" names no module`,
		},
		{
			name:     "a driver that calls no method is refused",
			manifest: driverWithoutACall,
			message:  `driver "grpc" in cell "grpc" calls no method of a controller`,
		},
		{
			name:     "a call without a controller is refused",
			manifest: driverWithABadCall,
			message:  `driver "grpc" in cell "grpc" calls "openChat", a call is written Controller.method`,
		},
		{
			name:     "a driver of a server that takes parameters of commands is refused",
			manifest: serverWithParameters,
			message:  `driver "grpc" in cell "grpc" takes the parameter shops, and only a driver with a command takes parameters`,
		},
		{
			name:     "a driver with a protocol that is not TCP or UDP is refused",
			manifest: driverWithAnUnknownProtocol,
			message:  `driver "grpc" in cell "grpc" has protocol "http" which is not TCP or UDP`,
		},
		{
			name:     "a driver with a command that is not lsp is refused",
			manifest: driverWithAnUnknownCommand,
			message:  `driver "grpc" in cell "grpc" has command "serve", the only command of a driver is lsp`,
		},
		{
			name:     "a screen whose command is not kebab case is refused",
			manifest: screenWithABadCommand,
			message:  `the screen of driver "grpc" in cell "grpc" has the command "Set Up", and a command name is kebab case`,
		},
		{
			name:     "a screen that starts with an unlisted method is refused",
			manifest: screenWithAnUnknownStart,
			message:  `the screen of driver "grpc" in cell "grpc" starts with "Setup.begin", and calls does not list this method`,
		},
		{
			name:     "a screen that applies an unlisted method is refused",
			manifest: screenWithAnUnknownApply,
			message:  `the screen of driver "grpc" in cell "grpc" applies "Machine.setup", and calls does not list this method`,
		},
		{
			name:     "a driver with no name is refused",
			manifest: driverWithoutName,
			message:  `cell "grpc" provides a driver with no name`,
		},
		{
			name:     "an adapter that implements no port is refused",
			manifest: adapterWithoutPort,
			message:  `adapter "hello_grpc_client" in cell "grpc" implements no port`,
		},
		{
			name:     "an adapter with no name is refused",
			manifest: adapterWithoutName,
			message:  `cell "grpc" provides an adapter with no name`,
		},
		{
			name:     "a driver config field with a type outside the list is refused",
			manifest: badFieldType,
			message: `config field "addr" of driver "grpc" in cell "grpc" has type "float" ` +
				`which is not one of string, integer, boolean, duration`,
		},
		{
			name:     "an adapter config field with a type outside the list is refused",
			manifest: badAdapterFieldType,
			message: `config field "addr" of adapter "hello_grpc_client" in cell "grpc" has type "port" ` +
				`which is not one of string, integer, boolean, duration`,
		},
		{
			name:     "a driver name that is not snake case is refused",
			manifest: driverWithABadName,
			message:  `driver name "GrpcDriver" in cell "grpc" is not snake case`,
		},
		{
			name:     "an adapter name that is not snake case is refused",
			manifest: adapterWithABadName,
			message:  `adapter name "HelloGrpcClient" in cell "grpc" is not snake case`,
		},
		{
			name:     "a port an adapter implements that is not a Rust ident is refused",
			manifest: adapterWithABadImplements,
			message: `adapter "hello_grpc_client" in cell "grpc" implements "hello-client" ` +
				`which is not a Rust ident`,
		},
		{
			name:     "a config field name that is not snake case is refused",
			manifest: configFieldWithABadName,
			message:  `config field "Addr" of driver "grpc" in cell "grpc" is not snake case`,
		},
		{
			name:     "a config field marked secret that carries a default is refused",
			manifest: secretFieldWithADefault,
			message: `config field "token" of driver "grpc" in cell "grpc" is marked secret and carries a default, ` +
				`a secret has no default because git holds no secret`,
		},
		{
			name:     "a config field marked secret that is not required is refused",
			manifest: secretFieldNotRequired,
			message: `config field "token" of driver "grpc" in cell "grpc" is marked secret and is not required, ` +
				`a secret is required because git holds no secret to fall back on`,
		},
		{
			name:     "a config field marked secret that is not a string is refused",
			manifest: secretFieldThatIsNoString,
			message: `config field "pin" of driver "grpc" in cell "grpc" is marked secret and has the type "integer", ` +
				`a secret is a string that nobody can guess`,
		},
		{
			name:     "a required adapter field that is not a string is refused",
			manifest: requiredAdapterFieldThatIsNoString,
			message: `config field "retries" of adapter "hello_grpc_client" in cell "grpc" is required and of type "integer", ` +
				`a required adapter field waits on its port choice and the config loader has no rule yet for a waiting key that is not a string`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := tc.manifest.Validate()
			if err == nil {
				t.Fatalf("validating returned no error")
			}

			if err.Error() != tc.message {
				t.Fatalf("got %q, want %q", err.Error(), tc.message)
			}
		})
	}
}

func TestValidateAcceptsTheGrpcCellExample(t *testing.T) {
	t.Parallel()

	if err := exampleManifest().Validate(); err != nil {
		t.Fatalf("validating the example returned %v", err)
	}
}

func TestWriteProducesAHeaderNamingTheGeneratorAndTheSameBytesEveryRun(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "cell", cellmanifest.FileName)

	if err := cellmanifest.Write(path, exampleManifest()); err != nil {
		t.Fatalf("writing the example returned %v", err)
	}

	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading back the example returned %v", err)
	}

	for run := range 5 {
		if err := cellmanifest.Write(path, exampleManifest()); err != nil {
			t.Fatalf("writing the example on run %d returned %v", run, err)
		}

		again, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading back the example on run %d returned %v", run, err)
		}

		if string(again) != string(first) {
			t.Fatalf("run %d wrote different bytes:\n%s\nwant\n%s", run, again, first)
		}
	}

	wantHeader := "# Code generated by grpc-rust-tonic. DO NOT EDIT.\n"
	if !strings.HasPrefix(string(first), wantHeader) {
		t.Fatalf("got first line %q, want %q", strings.SplitN(string(first), "\n", 2)[0], wantHeader)
	}
}

func TestWriteLeavesTheManifestReadableByEveryoneAndWritableByItsOwner(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "cell", cellmanifest.FileName)

	if err := cellmanifest.Write(path, exampleManifest()); err != nil {
		t.Fatalf("writing the example returned %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stating the written manifest returned %v", err)
	}

	if info.Mode().Perm() != 0o644 {
		t.Fatalf("got mode %v, want %v", info.Mode().Perm(), os.FileMode(0o644))
	}
}

func TestReadReturnsWhatWriteWrote(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), cellmanifest.FileName)

	if err := cellmanifest.Write(path, exampleManifest()); err != nil {
		t.Fatalf("writing the example returned %v", err)
	}

	back, err := cellmanifest.Read(path)
	if err != nil {
		t.Fatalf("reading the example returned %v", err)
	}

	parsed, err := cellmanifest.Parse([]byte(grpcCellExample))
	if err != nil {
		t.Fatalf("parsing the example returned %v", err)
	}

	if back.Cell != parsed.Cell || back.Generator != parsed.Generator {
		t.Fatalf("got cell %q generator %q, want cell %q generator %q",
			back.Cell, back.Generator, parsed.Cell, parsed.Generator)
	}

	if back.Provides.Drivers[0].Config["addr"].Default != parsed.Provides.Drivers[0].Config["addr"].Default {
		t.Fatalf("got default %v, want %v",
			back.Provides.Drivers[0].Config["addr"].Default,
			parsed.Provides.Drivers[0].Config["addr"].Default)
	}
}

func TestReadRefusesAPathThatDoesNotExist(t *testing.T) {
	t.Parallel()

	_, err := cellmanifest.Read(filepath.Join(t.TempDir(), "missing.yaml"))
	if err == nil {
		t.Fatal("reading a missing path returned no error")
	}

	if !strings.Contains(err.Error(), "reading cell manifest") {
		t.Fatalf("got %q, want it to contain %q", err.Error(), "reading cell manifest")
	}
}

func TestWriteRefusesAManifestValidateRefuses(t *testing.T) {
	t.Parallel()

	broken := exampleManifest()
	broken.Cell = ""

	err := cellmanifest.Write(filepath.Join(t.TempDir(), cellmanifest.FileName), broken)
	if err == nil {
		t.Fatal("writing a manifest with no cell name returned no error")
	}

	if !strings.Contains(err.Error(), "cell name is empty") {
		t.Fatalf("got %q, want it to contain %q", err.Error(), "cell name is empty")
	}
}

func TestFieldTypesHoldsTheFourTypesAConfigFieldMayCarry(t *testing.T) {
	t.Parallel()

	want := []string{"string", "integer", "boolean", "duration"}

	got := cellmanifest.FieldTypes()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
