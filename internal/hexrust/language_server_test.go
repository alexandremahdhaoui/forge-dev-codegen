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

package hexrust_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const menuServer = "src/driver/lsp/forge-dev.yaml"

func menuWith(t *testing.T, changes ...[3]string) (map[string]string, error) {
	t.Helper()

	root := programtest.CopyFiles(t, "../../demo/lsp-rust",
		"Cargo.toml", "controllers.yaml", "wiring.yaml", "forge-dev.yaml", "api/menu.v1.yaml",
		"src/driver/cli/forge-dev.yaml", commands, menuServer, "src/driver/lsp/lsp.yaml",
	)

	for _, change := range changes {
		programtest.Change(t, root, change[0], change[1], change[2])
	}

	for _, cell := range []string{"driver/cli", "driver/lsp"} {
		files, err := programtest.GenerateCell(t, root, cell)
		if err != nil {
			t.Fatalf("generating %s: %v", cell, err)
		}

		for path, content := range files {
			programtest.Write(t, root, path, content)
		}
	}

	return programtest.GenerateRoot(t, root)
}

func TestTheCommandLspBuildsTheControllersOfItsEventsAndHandsThemToTheServer(t *testing.T) {
	files, err := menuWith(t)
	if err != nil {
		t.Fatal(err)
	}

	source := files["src/bin/zz_generated_menu.rs"]
	for _, want := range []string{
		`"lsp" => run_lsp(arguments),`,
		"menu::config::MenuLspConfig::load(arguments)",
		"menu::driver::lsp::LspDriver::new(menu::driver::lsp::LspDriverParts {\n        language_controller,\n        menu_controller,\n    })",
		`"lint" => run_lint(arguments),`,
		"menu::config::MenuLintConfig::load(arguments)",
		`value: "PROJECT_DIR",`,
		"driver.lint(&project.to_string_lossy(), &config.only)?",
	} {
		if !strings.Contains(source, want) {
			t.Errorf("main misses %s\n%s", want, source)
		}
	}

	if strings.Contains(source, "tokio") {
		t.Errorf("a language server needs no async runtime\n%s", source)
	}

	for _, adapter := range []string{"project_directory", "embedded_documents"} {
		if files["src/adapter/zz_generated_"+adapter+".rs"] == "" {
			t.Errorf("the adapter %s is missing", adapter)
		}
	}
}

func TestAServerWhoseControllerHasNoPortsStillReadsItsOwnParameters(t *testing.T) {
	const (
		setting = "  menuDir:\n    type: string\n    format: directory\n    description: Directory that holds the file guests.txt\n"
		ports   = "    ports:\n      - kind: readFile\n        spec:\n          directory: menuDir\n"
	)

	files, err := menuWith(t, [3]string{"controllers.yaml", setting, ""}, [3]string{"controllers.yaml", ports, ""})
	if err != nil {
		t.Fatal(err)
	}

	source := files["src/bin/zz_generated_menu.rs"]
	for _, want := range []string{"let config = menu::config::MenuLspConfig::load(arguments)", "let config = menu::config::MenuLintConfig::load(arguments)"} {
		if !strings.Contains(source, want) {
			t.Errorf("main misses %s\n%s", want, source)
		}
	}
}

func TestOnlyTheCommandLintKeepsTheAnswersOfItsPorts(t *testing.T) {
	files, err := menuWith(t)
	if err != nil {
		t.Fatal(err)
	}

	source := files["src/bin/zz_generated_menu.rs"]
	server, lint, _ := strings.Cut(source, "fn run_lint(")

	const answersOnce = "MenuReadsSystem::new(menu_settings).that_answers_each_request_once()"
	if strings.Contains(server, "that_answers_each_request_once") || !strings.Contains(lint, answersOnce) {
		t.Errorf("want %s only in the command lint, got\n%s", answersOnce, source)
	}
}

func TestAWrongLanguageServerIsRefusedByName(t *testing.T) {
	for name, test := range map[string]struct {
		changes [][3]string
		want    string
	}{
		"an entry in the wiring": {
			[][3]string{{"wiring.yaml", "binary: menu\n", "binary: menu\ndrivers:\n  lsp:\n    enabled: true\n"}},
			`wiring driver "lsp": the command lsp starts this driver and nothing can switch it off, remove the entry`,
		},
		"a program without commands": {
			[][3]string{{"forge-dev.yaml", "    - driver/cli\n", ""}},
			`wiring driver "lsp": a command starts this driver, and the program has no commands, add the cell driver/cli`,
		},
		"a setting with the name of the flag": {
			[][3]string{{"controllers.yaml", "  menuDir:\n", "  handles:\n"}, {"controllers.yaml", "directory: menuDir", "directory: handles"}},
			`both spell the config key "handles", rename one so each key has one owner`,
		},
		"a command with the same name": {
			[][3]string{{commands, "  guests:\n", "  lsp:\n"}},
			`wiring driver "lsp": the command lsp exists already, rename the command in cli.yaml or keep only one driver with this command`,
		},
		"a command with the name lint": {
			[][3]string{{commands, "  guests:\n", "  lint:\n"}},
			`wiring driver "lsp": the command lint exists already, rename the command in cli.yaml or keep only one driver with this command`,
		},
		"a command that starts with the word lsp": {
			[][3]string{{commands, "  guests:\n", "  lsp list:\n"}},
			`wiring driver "lsp": the command lsp list begins with lsp, and the driver adds the command lsp, so list could also be an argument of lsp, rename the command in cli.yaml`,
		},
		"a command that starts with the word lint": {
			[][3]string{{commands, "  guests:\n", "  lint all:\n"}},
			`wiring driver "lsp": the command lint all begins with lint, and the driver adds the command lint, so all could also be an argument of lint, rename the command in cli.yaml`,
		},
	} {
		if _, err := menuWith(t, test.changes...); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: the error is %v, want %s", name, err, test.want)
		}
	}
}

func TestAProgramWithoutTheDocumentOfItsTypedDocumentsIsRefused(t *testing.T) {
	const names = "openapi:\n  specPath: ./api/menu.v1.yaml\n"

	_, err := menuWith(t, [3]string{"forge-dev.yaml", names, ""}, [3]string{"controllers.yaml", "list: Menu\n", "list: ServedDish\n"})

	want := "a port names the schema Menu, and forge-dev.yaml names no OpenAPI document, add openapi.specPath"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want the refusal %q, got %v", want, err)
	}
}

func TestASchemaWithTheFileOfThePortsOfAControllerIsRefusedWithBothDocuments(t *testing.T) {
	_, err := menuWith(t, [3]string{"api/menu.v1.yaml", "    Menu:\n", "    ArchivePorts:\n      type: object\n      properties:\n        a:\n          type: string\n    Menu:\n"}, [3]string{"controllers.yaml", "schema: Menu", "schema: ArchivePorts"}, [3]string{"controllers.yaml", "list: Menu\n", "list: ServedDish\n"})

	want := "two declarations of controllers.yaml and the OpenAPI document both give the file src/types/zz_generated_archive_ports.rs, rename one of them"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want the refusal %q, got %v", want, err)
	}
}

func TestATypeAndASchemaWithOneFileAreRefused(t *testing.T) {
	_, err := menuWith(t, [3]string{"controllers.yaml", "types:\n", "types:\n  Dish:\n    name: string\n"})

	want := "the type Dish of controllers.yaml and the schema Dish of the OpenAPI document both give the file dish.rs, rename the type"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want the refusal %q, got %v", want, err)
	}
}
