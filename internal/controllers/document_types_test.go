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

package controllers_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
)

const (
	library = `settings:
  shelfDir:
    type: string
    format: directory
    description: Directory of the media files
types:
  Title:
    title: string
controllers:
  Library:
    ports:
      - kind: readTypedDocuments
        spec:
          directory: shelfDir
          schema: Medium
    methods:
      list:
        answer:
          list: Medium
  Search:
    methods:
      find:
        input: Title
        answer: Title
`

	media = `openapi: 3.0.3
components:
  schemas:
    Medium:
      oneOf:
        - $ref: "#/components/schemas/Book"
        - $ref: "#/components/schemas/Film"
      discriminator:
        propertyName: kind
    Book:
      type: object
      required:
        - kind
        - pages
      properties:
        kind:
          type: string
        pages:
          type: integer
        words:
          type: object
          additionalProperties:
            type: array
            items:
              type: string
    Film:
      type: object
      properties:
        kind:
          type: string
        book:
          $ref: "#/components/schemas/Book"
    Shelf:
      type: object
      properties:
        height:
          type: integer
`

	config = "name: library\nopenapi:\n  specPath: ./api/media.v1.yaml\n"
)

func readLibrary(t *testing.T, declared, config, document string) (controllers.Spec, error) {
	t.Helper()

	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "api"), 0o750); err != nil {
		t.Fatal(err)
	}

	for name, content := range map[string]string{"controllers.yaml": declared, "forge-dev.yaml": config, "api/media.v1.yaml": document} {
		if content == "" {
			continue
		}

		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return controllers.Read(root)
}

func TestADocumentWithoutAUsableSchemaIsNamedByItsFile(t *testing.T) {
	for name, document := range map[string]string{"no byte": "", "no YAML": "a: [\n", "another schema": strings.ReplaceAll(media, "Medium", "Work")} {
		root := t.TempDir()

		for file, content := range map[string]string{"controllers.yaml": library, "forge-dev.yaml": "openapi:\n  specPath: ./media.v1.yaml\n", "media.v1.yaml": document} {
			if err := os.WriteFile(filepath.Join(root, file), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		if _, err := controllers.Read(root); err == nil || !strings.Contains(err.Error(), "reading media.v1.yaml: a method answers the schema Medium: ") {
			t.Errorf("%s: want the name of the file, got %v", name, err)
		}
	}
}

func TestAMethodAnswersTheSchemaThatItsControllerReadsFromFiles(t *testing.T) {
	spec, err := readLibrary(t, library, config, media)
	if err != nil {
		t.Fatal(err)
	}

	medium, known := spec.Type("Medium")
	if want := []controllers.Choice{{Variant: "Book", Type: "Book"}, {Variant: "Film", Type: "Film"}}; !known || !reflect.DeepEqual(medium.Choices, want) {
		t.Errorf("the choices are %+v, want %+v", medium.Choices, want)
	}

	shapes := map[string]string{}

	for _, name := range []string{"Book", "Film"} {
		held, _ := spec.Type(name)
		for _, f := range held.Fields {
			shapes[name+"."+f.Name] = f.Shape.String()
		}
	}

	want := map[string]string{
		"Book.kind": "string", "Book.pages": "integer", "Book.words": "optional of map of list of string",
		"Film.kind": "optional of string", "Film.book": "optional of Book",
	}
	if !reflect.DeepEqual(shapes, want) {
		t.Errorf("the fields are %v, want %v", shapes, want)
	}

	if len(spec.Types) != 1 {
		t.Errorf("the types of the file are %+v, and a type of the OpenAPI document is none of them", spec.Types)
	}

	if _, known := spec.Type("Shelf"); known {
		t.Error("Shelf is a type, and no method answers it")
	}
}

func TestEveryOtherSchemaOfAnOpenAPIDocumentIsRefusedByName(t *testing.T) {
	const reads = "          schema: Medium\n"

	for name, tc := range map[string]struct{ old, replacement, config, document, want string }{
		"a schema that no port reads":      {"list: Medium", "list: Shelf", config, media, `controller "Library": method "list": answer Shelf is not a type, the types are Title, and the only schemas that a method answers are those that its controller reads from files, here Medium`},
		"a part of the schema":             {"list: Medium", "list: Book", config, media, `answer Book is not a type, the types are Title, and the only schemas that a method answers are those that its controller reads from files, here Medium`},
		"a schema of another controller":   {"answer: Title", "answer: Medium", config, media, `controller "Search": method "find": answer Medium is not a type, the types are Title`},
		"a schema as the input":            {"input: Title", "input: Medium", config, media, `controller "Search": method "find": input Medium is not a type, the types are Title`},
		"a config without a document":      {"", "", "name: library\n", media, "a method answers the schema Medium, and forge-dev.yaml names no OpenAPI document, add openapi.specPath"},
		"no config":                        {"", "", "", media, "a method answers the schema Medium, and forge-dev.yaml names no OpenAPI document, add openapi.specPath"},
		"a document that does not exist":   {"", "", config, "", "reading the OpenAPI document of the schema Medium: open "},
		"a schema that the document lacks": {reads, "          schema: Media\n", config, media, "answer Medium is not a type, the types are Title, and the only schemas that a method answers are those that its controller reads from files, here Media"},
		"a schema without a type":          {"", "", config, strings.Replace(media, "      discriminator:\n        propertyName: kind\n", "", 1), `a method answers the schema Medium: schema "Medium": its oneOf has no discriminator`},
	} {
		t.Run(name, func(t *testing.T) {
			declared := strings.Replace(library, tc.old, tc.replacement, 1)
			if tc.old != "" && declared == library {
				t.Fatalf("the program never held %q", tc.old)
			}

			_, err := readLibrary(t, declared, tc.config, tc.document)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal with %q, got %v", tc.want, err)
			}
		})
	}
}
