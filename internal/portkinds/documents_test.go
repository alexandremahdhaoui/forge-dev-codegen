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

package portkinds

import (
	"strings"
	"testing"
)

const menus = `openapi: 3.0.3
components:
  schemas:
    Dish:
      type: object
      properties:
        minutes:
          type: integer
    Menu:
      type: object
      properties:
        first:
          $ref: "#/components/schemas/Dish"
    Mood:
      type: string
`

func portsOfDocuments(t *testing.T, schemas ...string) CommandPorts {
	t.Helper()

	directories := []string{"homeDir", "home2Dir"}
	cell := writeFileCell()
	cell.Parameters = append(cell.Parameters, Parameter{Name: "home2Dir", Format: "directory"})

	for i, schema := range schemas {
		cell.Commands[0].Ports = append(cell.Commands[0].Ports, CommandPort{Kind: "readTypedDocuments", Settings: map[string]string{"directory": directories[i], "schema": schema}})
	}

	return resolved(t, cell)
}

func filesOfDocuments(t *testing.T, ports CommandPorts) map[string]string {
	t.Helper()

	described, err := ports.Described([]byte(menus))
	if err != nil {
		t.Fatalf("reading the schemas: %v", err)
	}

	files, err := described.RustFiles(sampleHeader, "crate::")
	if err != nil {
		t.Fatalf("rendering: %v", err)
	}

	byName := map[string]string{}
	for _, file := range files {
		byName[file.Layer+"/"+file.Alias] = file.Content
	}

	return byName
}

func TestTwoPortsWithTwoSchemasShareTheTypesThatBothReach(t *testing.T) {
	files := filesOfDocuments(t, portsOfDocuments(t, "Menu", "Dish"))

	for file, wanted := range map[string][]string{
		"port/apply_reads": {
			"fn read_typed_documents_in_home_dir(&self) -> Result<Vec<TypedDocument<crate::types::menu::Menu>>, ReadError>;",
			"fn read_typed_documents_in_home2_dir(&self) -> Result<Vec<TypedDocument<crate::types::dish::Dish>>, ReadError>;",
		},
		"adapter/apply_reads_system": {
			`read_typed_documents::read(&self.settings.home_dir, "Menu")`,
			`read_typed_documents::read(&self.settings.home2_dir, "Dish")`,
		},
		"types/dish": {"    pub minutes: Option<i64>,"},
		"types/menu": {"    pub first: Option<super::dish::Dish>,"},
	} {
		for _, text := range wanted {
			if !strings.Contains(files[file], text) {
				t.Errorf("%s holds no %q\n%s", file, text, files[file])
			}
		}
	}
}

func TestOnlyTheAdapterOfTypedDocumentsNamesTheLibraryThatReadsThem(t *testing.T) {
	for file, content := range filesOfDocuments(t, portsOfDocuments(t, "Menu")) {
		if strings.Contains(content, "rust_lsp_common") && !strings.HasPrefix(file, "adapter/") {
			t.Errorf("%s names the library rust-lsp-common, and a controller sees this file", file)
		}
	}
}

func TestAPortWithASchemaThatTheDocumentCannotGiveIsRefused(t *testing.T) {
	for _, tc := range []struct{ name, schema, document, want string }{
		{"no document", "Menu", "", "a port names the schema Menu, and forge-dev.yaml names no OpenAPI document, add openapi.specPath"},
		{"an unknown schema", "Card", menus, `the schema Card of a port: the schema "Card" is unknown, the schemas of the OpenAPI document are Dish, Menu, Mood`},
		{"a schema that is no object", "Mood", menus, `the schema Mood of a port: schema "Mood": it becomes no struct, write an object with properties or a oneOf with a discriminator`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := portsOfDocuments(t, tc.schema).Described([]byte(tc.document))
			if err == nil || err.Error() != tc.want {
				t.Fatalf("want the refusal %q, got %v", tc.want, err)
			}
		})
	}
}

func TestAPortWhoseSchemaNobodyReadGivesNoFile(t *testing.T) {
	_, err := portsOfDocuments(t, "Menu").RustFiles(sampleHeader, "crate::")
	if err == nil || err.Error() != "the schema Menu of a port is not read yet" {
		t.Fatalf("want a refusal, got %v", err)
	}
}

func TestAToolWithoutTypedDocumentsReadsNoDocument(t *testing.T) {
	ports, err := resolved(t, writeFileCell()).Described([]byte("no: [ YAML"))
	if err != nil || len(ports.DocumentTypes()) > 0 {
		t.Fatalf("want no type and no refusal, got %v and %v", ports.DocumentTypes(), err)
	}
}

func TestTheCrateOfTypedDocumentsNamesItsRevision(t *testing.T) {
	want := `rust-lsp-common = { git = "https://github.com/alexandremahdhaoui/rust-lsp-common", rev = "298339f", optional = true }`
	if got := portsOfDocuments(t, "Menu").Crates()[0].Line(); got != want {
		t.Errorf("the line for Cargo.toml is %s, want %s", got, want)
	}
}
