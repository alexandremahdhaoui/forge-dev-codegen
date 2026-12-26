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

package hexrust_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/healthchecks"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

type configProperty struct {
	Default      any    `json:"default"`
	Description  string `json:"description"`
	Env          string `json:"x-env"`
	Flag         string `json:"x-flag"`
	Secret       bool   `json:"x-secret"`
	RequiredWhen *struct {
		Key    string `json:"key"`
		Equals string `json:"equals"`
	} `json:"x-required-when"`
	ListenProtocol string `json:"x-listen-protocol"`
}

func TestTheConfigSpecNamesTheProgramAndEveryAddressOnWhichADriverListens(t *testing.T) {
	root := copyOfTheProgram(t)

	for protocol, want := range map[string]map[string]string{
		"TCP": {"healthAddr": "TCP", "lines_addr": "TCP"},
		"UDP": {"healthAddr": "TCP", "lines_addr": "UDP"},
	} {
		programtest.Set(t, root, linesFile, "provides drivers 0 protocol", protocol)

		files, err := programtest.GenerateRoot(t, root)
		if err != nil {
			t.Fatal(err)
		}

		var spec struct {
			Info       map[string]string `json:"info"`
			Components struct {
				Schemas map[string]struct {
					Properties map[string]configProperty `json:"properties"`
				} `json:"schemas"`
			} `json:"components"`
		}

		if err := yaml.Unmarshal([]byte(files[hexrust.ConfigSpecFile]), &spec); err != nil {
			t.Fatal(err)
		}

		info := map[string]string{
			"title": "social", "version": "0.1.0", "description": "A program with a login, two stores, a feed, a clock, files and a client",
		}
		if !reflect.DeepEqual(spec.Info, info) {
			t.Errorf("the info is %v, want %v", spec.Info, info)
		}

		listening := map[string]string{}

		for name, property := range spec.Components.Schemas["Spec"].Properties {
			if property.ListenProtocol != "" {
				listening[name] = property.ListenProtocol
			}
		}

		if !reflect.DeepEqual(listening, want) {
			t.Errorf("the addresses on which the program listens are %v, want %v", listening, want)
		}
	}
}

func TestEveryFileOfTheRootHasItsPlace(t *testing.T) {
	files, err := generate(t, copyOfTheProgram(t), cellsOfTheProgram...)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"src/adapter/mod.rs",
		"src/adapter/zz_generated_chat_event_memory_feed.rs",
		"src/adapter/zz_generated_chat_memory.rs",
		"src/adapter/zz_generated_chat_sqlite.rs",
		"src/adapter/zz_generated_clock_system.rs",
		"src/adapter/zz_generated_note_reads_system.rs",
		"src/adapter/zz_generated_pass_memory.rs",
		"src/adapter/zz_generated_run_system.rs",
		"src/adapter/zz_generated_ticket_verifier_client.rs",
		"src/adapter/zz_generated_ticket_verifier_secret.rs",
		"src/bin/zz_generated_social.rs",
		"src/config/mod.rs",
		"src/controller/mod.rs",
		"src/controller/zz_generated_authentication_controller.rs",
		"src/controller/zz_generated_authentication_controller_impl.rs",
		"src/controller/zz_generated_changes.rs",
		"src/controller/zz_generated_changes_run.rs",
		"src/controller/zz_generated_controller_error.rs",
		"src/controller/zz_generated_friend_controller.rs",
		"src/controller/zz_generated_friend_controller_impl.rs",
		"src/controller/zz_generated_port_errors.rs",
		"src/driver/health/mod.rs",
		"src/driver/mod.rs",
		"src/lib.rs",
		"src/port/mod.rs",
		"src/port/zz_generated_chat_event_subscribe.rs",
		"src/port/zz_generated_chat_store.rs",
		"src/port/zz_generated_identity_client.rs",
		"src/port/zz_generated_ticket_verifier.rs",
		"src/types/mod.rs",
		"src/types/zz_generated_identity_messages.rs",
		"src/types/zz_generated_mood.rs",
		"src/types/zz_generated_subject.rs",
		"src/util/mod.rs",
		"zz_generated_clippy.toml",
		"zz_generated_config_spec.yaml",
	} {
		if files[want] == "" {
			t.Errorf("the root holds no %s", want)
		}
	}

	if _, built := files[hexrust.BuildScriptFile]; built {
		t.Error("no cell has a build script and the root has one")
	}

	for path, content := range files {
		if strings.Contains(content, "#[path") {
			t.Errorf("%s names a file with an attribute", path)
		}
	}
}

func TestTheRootMountsTheLayersAndEachLayerMountsItsCells(t *testing.T) {
	files, err := generate(t, copyOfTheProgram(t), cellsOfTheProgram...)
	if err != nil {
		t.Fatal(err)
	}

	for path, want := range map[string]string{
		"src/lib.rs":            "#[cfg(feature = \"layer-types\")]\npub mod types;\npub mod util;\n",
		"src/driver/mod.rs":     "\npub mod health;\npub mod lines;\npub mod tray;\n",
		"src/adapter/mod.rs":    "\npub mod identity_client;\npub mod zz_generated_chat_event_memory_feed;\n",
		"src/util/mod.rs":       "\npub mod first_line;\n",
		"src/controller/mod.rs": "#[cfg(feature = \"layer-controller\")]\nmod friend_controller;\n",
	} {
		if !strings.Contains(files[path], want) {
			t.Errorf("%s lacks %q\n%s", path, want, files[path])
		}
	}

	if strings.Contains(files["src/lib.rs"], "lines") || strings.Contains(files["src/driver/mod.rs"], "pub use") {
		t.Error("the root mounts a cell, or the drivers export names")
	}
}

func TestEveryKeyOfTheConfigNamesItsProgramAndItsOwner(t *testing.T) {
	root := copyOfTheProgram(t)
	programtest.Set(t, root, clientFile, "provides adapters 0 config endpoint description", "")

	files, err := generate(t, root, cellsOfTheProgram...)
	if err != nil {
		t.Fatal(err)
	}

	var spec struct {
		Paths      any `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Required   []string                  `json:"required"`
				Properties map[string]configProperty `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}

	if err := yaml.Unmarshal([]byte(files[hexrust.ConfigSpecFile]), &spec); err != nil {
		t.Fatal(err)
	}

	held := spec.Components.Schemas["Spec"]
	if spec.Paths != nil || !slices.Equal(held.Required, []string{"homeDir"}) {
		t.Errorf("the spec has the paths %v and requires %v", spec.Paths, held.Required)
	}

	if endpoint := held.Properties["identity_client_endpoint"]; endpoint.Description != "The identity client endpoint of social" {
		t.Errorf("a key without a description gets %q", endpoint.Description)
	}

	secrets, waiting := []string{}, map[string]string{}

	for name, property := range held.Properties {
		if property.Secret {
			secrets = append(secrets, name)
		}

		if property.RequiredWhen != nil {
			waiting[name] = property.RequiredWhen.Key + " is " + property.RequiredWhen.Equals
		}
	}

	if !slices.Equal(secrets, []string{"ticket_verifier_secret_secret"}) {
		t.Errorf("the secrets are %v", secrets)
	}

	if want := map[string]string{
		"identity_client_endpoint":      "identity_client is identity_client",
		"ticket_verifier_secret_id":     "ticket_verifier is ticket_verifier_secret",
		"ticket_verifier_secret_secret": "ticket_verifier is ticket_verifier_secret",
	}; !reflect.DeepEqual(waiting, want) {
		t.Errorf("the waiting keys are %v, want %v", waiting, want)
	}

	for name, want := range map[string]configProperty{
		"chat_store":       {Default: "chat_sqlite", Env: "SOCIAL_CHAT_STORE", Flag: "chat-store"},
		"chat_sqlite_path": {Default: ":memory:", Env: "SOCIAL_CHAT_SQLITE_PATH", Flag: "chat-sqlite-path"},
		"clock":            {Default: "clock_system", Env: "SOCIAL_CLOCK", Flag: "clock"},

		"identity_client_time_limit": {Default: "5s", Env: "SOCIAL_IDENTITY_CLIENT_TIME_LIMIT", Flag: "identity-client-time-limit"},

		"driver_lines": {Default: true, Env: "SOCIAL_DRIVER_LINES", Flag: "driver-lines"},
		"lines_addr":   {Default: "127.0.0.1:0", Env: "SOCIAL_LINES_ADDR", Flag: "lines-addr"},
		"noteDir":      {Default: "{homeDir}/notes", Env: "SOCIAL_NOTE_DIR"},
		"healthAddr":   {Default: "0.0.0.0:8081", Env: "SOCIAL_HEALTH_ADDR", Flag: "health-addr"},
		"homeDir":      {Env: "HOME"},
		"stateDir":     {Default: "{homeDir}/.local/state/social", Env: "SOCIAL_STATE_DIR"},
	} {
		got := held.Properties[name]
		if got.Default != want.Default || got.Env != want.Env || got.Flag != want.Flag {
			t.Errorf("the key %s is %+v, want %+v", name, got, want)
		}
	}
}

func TestTheRootIncludesTheBuildScriptOfEachCellFromItsNewPlace(t *testing.T) {
	root := copyOfTheProgram(t)
	programtest.Set(t, root, linesFile, "buildScript", "zz_generated_build.rs")
	programtest.Set(t, root, clientFile, "buildScript", "zz_generated_build.rs")

	files, err := generate(t, root, cellsOfTheProgram...)
	if err != nil {
		t.Fatal(err)
	}

	script := files[hexrust.BuildScriptFile]

	for _, want := range []string{
		`include!("src/adapter/identity_client/zz_generated_build.rs");`,
		`include!("src/driver/lines/zz_generated_build.rs");`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the build script lacks %q\n%s", want, script)
		}
	}

	first, second := strings.Index(script, "build_identity_client("), strings.Index(script, "build_lines(")

	if strings.Count(script, "fn main()") != 1 || first == -1 || first > second {
		t.Errorf("the build script calls the cells in another order\n%s", script)
	}
}

func TestAProgramWithoutALoginAndWithoutAClientHasNoneOfTheirFiles(t *testing.T) {
	root := t.TempDir()
	write := writeUnder(t, root)

	write("Cargo.toml", "[package]\nname = \"plain\"\n\n[dependencies]\nanyhow = \"1\"\nserde = \"1\"\nserde-saphyr = \"3.1\"\ntokio = \"1\"\n")
	write("controllers.yaml", "types:\n  Word:\n    text: string\ncontrollers:\n  Word:\n    methods:\n      say:\n        input: Word\n")
	write("wiring.yaml", "binary: plain\ndrivers:\n  lines:\n    enabled: false\n")
	write("src/driver/lines/forge-dev.yaml", "name: plain\n")
	write(linesFile, "version: \"1\"\ncell: lines\ngenerator: a test\nprovides:\n  drivers:\n    - name: lines\n      type: LineDriver\n      module: driver::lines\n      calls:\n        - Word.say\n")

	files, err := generate(t, root, "driver/lines")
	if err != nil {
		t.Fatal(err)
	}

	for _, unwanted := range []string{
		"src/controller/zz_generated_authentication_controller.rs",
		"src/controller/zz_generated_changes.rs",
		"src/controller/zz_generated_port_errors.rs",
		"src/driver/health/mod.rs",
		"src/port/zz_generated_ticket_verifier.rs",
		"src/port/zz_generated_token_source.rs",
		"src/types/zz_generated_run.rs",
		"src/types/zz_generated_subject.rs",
		"src/util/mod.rs",
	} {
		if _, given := files[unwanted]; given {
			t.Errorf("the root holds %s", unwanted)
		}
	}

	if strings.Contains(files[hexrust.ConfigSpecFile], healthchecks.Setting) || strings.Contains(files["src/bin/zz_generated_plain.rs"], "health") {
		t.Error("a program that listens on no address has health checks")
	}

	if strings.Contains(files["src/types/zz_generated_word.rs"], "serde") {
		t.Error("a type that no store holds needs serde")
	}
}

func TestAWrongListOfCellsIsRefusedByName(t *testing.T) {
	for name, c := range map[string]struct {
		cells []string
		want  string
	}{
		"a cell in the old place":     {[]string{"lines"}, `mounting cell "lines": a cell is a directory of src/driver or src/adapter, such as driver/rest or adapter/identity_client`},
		"a cell in a cell":            {[]string{"driver/lines/deep"}, "a cell is a directory of src/driver or src/adapter"},
		"a name that is no module":    {[]string{"driver/my-lines"}, `"my-lines" is not a name Rust can spell as a module`},
		"a cell that is listed twice": {[]string{"driver/tray", "driver/tray"}, `mounting cell "driver/tray": it is listed twice`},
		"the name of the health":      {[]string{"driver/health"}, `mounting cell "driver/health": hexagonal-rust writes the driver health itself, it answers /healthz and /readyz, so choose another name`},
		"a driver without a mod.rs":   {[]string{"driver/web"}, "src/driver/web/forge-dev.yaml is missing, a listed cell owns its own generator"},
		"a method that nobody calls":  {[]string{"driver/lines", "adapter/identity_client"}, "no driver calls Note.write, remove the method from controllers.yaml or call it in a driver"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := generate(t, copyOfTheProgram(t), c.cells...); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("the error is %v, want %s", err, c.want)
			}
		})
	}
}

func TestTheLayoutHoldsOnlyTheListOfCells(t *testing.T) {
	cells, err := hexrust.CellsFromLayout(map[string]any{"cells": []any{"driver/rest", "adapter/identity_client"}})
	if err != nil || !slices.Equal(cells, []string{"driver/rest", "adapter/identity_client"}) {
		t.Errorf("the cells are %v and the error is %v", cells, err)
	}

	for want, layout := range map[string]map[string]any{
		`reading layout: unknown key "helpers", the only key is cells`:       {"helpers": []any{"presence"}},
		`reading layout: unknown key "ports", the only key is cells`:         {"cells": []any{}, "ports": []any{}},
		"cells is a list of directories below src, such as driver/rest":      {"cells": "rest"},
		"reading cells entry 1: it is a directory below src, such as driver": {"cells": []any{"driver/rest", 7}},
	} {
		if _, err := hexrust.CellsFromLayout(layout); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the error is %v, want %s", err, want)
		}
	}
}

func TestTheRootNeedsAServiceNameAndAWiring(t *testing.T) {
	for want, options := range map[string]hexrust.Options{
		"the service name is required":       {Wiring: []byte("binary: a")},
		"names no wiring file":               {Service: "a"},
		`binary "1a" is not a name Rust can`: {Service: "a", Wiring: []byte("binary: 1a")},
	} {
		if _, err := hexrust.Generate(options); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the error is %v, want %s", err, want)
		}
	}
}
