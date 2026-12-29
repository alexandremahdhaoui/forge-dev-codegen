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

package documenttypes_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/documenttypes"
)

const document = `openapi: 3.0.3
components:
  schemas:
    Resource:
      oneOf:
        - $ref: "#/components/schemas/Profile"
        - $ref: "#/components/schemas/Resolver"
      discriminator:
        propertyName: kind
    Head:
      type: object
      required:
        - kind
      properties:
        kind:
          type: string
        labels:
          type: object
          additionalProperties:
            type: string
    Profile:
      allOf:
        - $ref: "#/components/schemas/Head"
        - type: object
          required:
            - refs
            - type
          properties:
            refs:
              type: array
              items:
                $ref: "#/components/schemas/Reference"
            type:
              type: boolean
            owner:
              description: Person who answers
              allOf:
                - $ref: "#/components/schemas/Reference"
    Reference:
      type: object
      required:
        - name
      properties:
        name:
          $ref: "#/components/schemas/Name"
        weight:
          type: number
          nullable: true
        below:
          type: array
          items:
            $ref: "#/components/schemas/Reference"
    Name:
      type: string
      minLength: 2
    Resolver:
      allOf:
        - $ref: "#/components/schemas/Head"
        - properties:
            count:
              type: integer
    Unused:
      type: object
      format: engine
`

func read(t *testing.T, text, name string) []documenttypes.Type {
	t.Helper()

	types, err := documenttypes.Read([]byte(text), name)
	if err != nil {
		t.Fatalf("reading the schemas: %v", err)
	}

	return types
}

func TestASchemaGivesOneRustTypeForEachObjectThatItReaches(t *testing.T) {
	want := []string{
		"profile Profile kind=kind:String labels=labels:Option<std::collections::BTreeMap<String, String>> owner=owner:Option<super::reference::Reference> refs=refs:Vec<super::reference::Reference> type=r#type:bool",
		"reference Reference below=below:Option<Vec<super::reference::Reference>> name=name:String weight=weight:Option<f64>",
		"resolver Resolver count=count:Option<i64> kind=kind:String labels=labels:Option<std::collections::BTreeMap<String, String>>",
		"resource Resource by kind Profile=Profile:super::profile::Profile Resolver=Resolver:super::resolver::Resolver",
	}

	got := []string{}

	for _, held := range read(t, document, "Resource") {
		line := held.Snake + " " + held.Name
		if held.Discriminator != "" {
			line += " by " + held.Discriminator
		}

		for _, f := range held.Fields {
			line += " " + f.Name + "=" + f.Ident + ":" + f.Rust()
		}

		for _, c := range held.Choices {
			line += " " + c.Word + "=" + c.Variant + ":" + c.Rust()
		}

		got = append(got, line)
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("the types are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAPropertyWithAWordOfYAML11KeepsItsName(t *testing.T) {
	names := []string{}

	text := "components:\n  schemas:\n    Position:\n      type: object\n      required:\n        - y\n        - off\n      properties:\n"
	for _, name := range []string{"N", "Yes", "off", "on", "x", "y"} {
		text += "        " + name + ":\n          type: integer\n"
	}

	for _, field := range read(t, text, "Position")[0].Fields {
		names = append(names, field.Name+" "+field.Rust())
	}

	want := []string{"N Option<i64>", "Yes Option<i64>", "off i64", "on Option<i64>", "x Option<i64>", "y i64"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("the properties are %v, want %v", names, want)
	}
}

func TestAMappingGivesTheWordsAndTheVariantsOfTheChoices(t *testing.T) {
	text := strings.Replace(document, "        propertyName: kind\n", "        propertyName: kind\n        mapping:\n          the-profile: \"#/components/schemas/Profile\"\n", 1)

	for _, held := range read(t, text, "Resource") {
		want := []documenttypes.Choice{{Word: "the-profile", Variant: "TheProfile", Type: "Profile"}}
		if held.Name == "Resource" && !reflect.DeepEqual(held.Choices, want) {
			t.Errorf("the choices are %+v, want %+v", held.Choices, want)
		}
	}
}

func TestAReferenceToASetThatTheSameSchemaDefinesIsAccepted(t *testing.T) {
	text := strings.Replace(document, "      minLength: 2\n", "      x-defines: name\n", 1)
	text = strings.Replace(text, "            count:\n              type: integer\n", "            other:\n              type: string\n              x-refers: name\n", 1)

	if len(read(t, text, "Resource")) != 4 {
		t.Error("the schema with a reference gives other types")
	}
}

func TestASchemaWithoutARustTypeIsRefusedByName(t *testing.T) {
	for name, tc := range map[string]struct{ old, replacement, want string }{
		"an unknown schema":                    {"    Resource:\n", "    Resources:\n", `the schema "Resource" is unknown, the schemas of the OpenAPI document are Head, Name, Profile, Reference, Resolver, Resources, Unused`},
		"a reference to an unknown schema":     {"          $ref: \"#/components/schemas/Name\"", "          $ref: \"#/components/schemas/Nome\"", `property "name": the schema "Nome" is unknown`},
		"a choice of an unknown schema":        {"schemas/Resolver\"\n      disc", "schemas/Solver\"\n      disc", `the schema "Solver" is unknown`},
		"a default":                            {"      minLength: 2\n", "      default: ada\n", `property "name": schema "Name": unknown key "default", the keys are $ref, additionalProperties`},
		"a format":                             {"      minLength: 2\n", "      format: engine\n", `property "name": schema "Name": unknown key "format"`},
		"no discriminator":                     {"      discriminator:\n        propertyName: kind\n", "", `schema "Resource": its oneOf has no discriminator`},
		"a discriminator without its property": {"        propertyName: kind\n", "        mapping:\n          a: Profile\n", `its discriminator has no propertyName`},
		"a discriminator with an unknown key":  {"        propertyName: kind\n", "        propertyName: kind\n        name: a\n", `discriminator: unknown key "name", the keys are mapping, propertyName`},
		"a mapping to an unknown schema":       {"        propertyName: kind\n", "        propertyName: kind\n        mapping:\n          a: Nope\n", `the choice "a": the schema "Nope" is unknown`},
		"a property that no choice has":        {"        propertyName: kind\n", "        propertyName: sort\n", `the discriminator reads the property "sort", and the schema "Profile" has no such property`},
		"a choice in place":                    {"        - $ref: \"#/components/schemas/Resolver\"\n", "        - type: object\n", "choice 1 of oneOf is no $ref, write the choice as a schema below components.schemas"},
		"properties beside oneOf":              {"      discriminator:\n", "      properties:\n        a:\n          type: string\n      discriminator:\n", "it holds properties beside oneOf, move the properties into each choice with allOf"},
		"two variants with one name":           {"        propertyName: kind\n", "        propertyName: kind\n        mapping:\n          a-b: Profile\n          a_b: Resolver\n", `the choices "a-b" and "a_b" both give the Rust variant AB`},
		"a variant without a name":             {"        propertyName: kind\n", "        propertyName: kind\n        mapping:\n          self: Profile\n", `the choice "self" gives no name of a Rust variant`},
		"an object in place":                   {"          type: number\n          nullable: true\n", "          type: object\n          properties:\n            a:\n              type: string\n", `property "weight": it describes an object in place, write the object as a schema below components.schemas and name the schema with $ref`},
		"a map of any value":                   {"          additionalProperties:\n            type: string\n", "          additionalProperties: true\n", "additionalProperties is true, so any value fits and the value has no Rust type, write a schema"},
		"an object without keys":               {"          additionalProperties:\n            type: string\n", "", `property "labels": its type is object, and additionalProperties is missing`},
		"a list without items":                 {"          type: array\n          items:\n            $ref: \"#/components/schemas/Reference\"\n", "          type: array\n", `property "below": its type is array, and items is missing`},
		"a value without a type":               {"      type: string\n      minLength: 2\n", "      minLength: 2\n", `property "name": it names no type, so the value has no Rust type`},
		"an unknown type":                      {"      type: string\n      minLength: 2\n", "      type: text\n", `property "name": the type "text" is unknown, the types are array, boolean, integer, number, object, string`},
		"a list of types":                      {"      type: string\n      minLength: 2\n", "      type:\n        - string\n        - \"null\"\n", `type holds ["string","null"], write one word such as string, and nullable: true for a value that may be empty`},
		"two types in one value":               {"          $ref: \"#/components/schemas/Name\"", "          type: integer\n          allOf:\n            - $ref: \"#/components/schemas/Name\"", "two parts give the value two types, integer and string"},
		"two types of one property":            {"            count:\n              type: integer\n", "            kind:\n              type: integer\n", `property "kind": two parts of allOf give the property two types, String and i64`},
		"a schema that is no object":           {"        - $ref: \"#/components/schemas/Resolver\"\n", "        - $ref: \"#/components/schemas/Name\"\n", `schema "Name": it becomes no struct, write an object with properties or a oneOf with a discriminator`},
		"an object with properties and free":   {"        - properties:\n", "        - additionalProperties:\n            type: string\n          properties:\n", "it holds properties and additionalProperties, a Rust type is a struct or a map, keep one of them"},
		"an object without any property":       {"      type: object\n      required:\n        - name\n      properties:\n        name:\n          $ref: \"#/components/schemas/Name\"\n        weight:\n          type: number\n          nullable: true\n        below:\n          type: array\n          items:\n            $ref: \"#/components/schemas/Reference\"\n", "      type: object\n      properties: {}\n", `schema "Reference": its properties name no property`},
		"a required key without a property":    {"            - refs\n", "            - ref\n", `required names "ref", the properties are kind, labels, owner, refs, type`},
		"two properties with one name in Rust": {"            count:\n", "            label-s:\n              type: string\n            label_s:\n", `the properties "label-s" and "label_s" both have the name label_s in Rust`},
		"a property without a name in Rust":    {"            count:\n", "            4you:\n", `property "4you": the name gives no name of a Rust field`},
		"a schema that refers to itself":       {"      type: string\n      minLength: 2\n", "      $ref: \"#/components/schemas/Name\"\n", `the schema "Name" refers only to itself, write its type`},
		"a type that holds itself":             {"          type: number\n          nullable: true\n", "          $ref: \"#/components/schemas/Reference\"\n", `schema "Reference": it holds itself through Reference, Reference, put a list or a map in between`},
		"a reference to an unknown set":        {"      minLength: 2\n", "      x-refers: guest\n", `x-refers names the set "guest", and no schema below "Resource" defines the set with x-defines, so no value is ever right`},
		"a key that stands twice":              {"components:\n", "openapi: 3.0.3\ncomponents:\n", "parsing the document that openapi.specPath names"},
	} {
		t.Run(name, func(t *testing.T) {
			text := strings.Replace(document, tc.old, tc.replacement, 1)
			if text == document {
				t.Fatalf("the document never held %q", tc.old)
			}

			_, err := documenttypes.Read([]byte(text), "Resource")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal with %q, got %v", tc.want, err)
			}
		})
	}
}

func TestASchemaThatARustFileCannotNameIsRefused(t *testing.T) {
	for _, name := range []string{"Option", "Match", "resource", "Two-Words"} {
		text := "components:\n  schemas:\n    " + name + ":\n      type: object\n      properties:\n        a:\n          type: string\n"

		_, err := documenttypes.Read([]byte(text), name)
		if err == nil || !strings.Contains(err.Error(), "the name gives no name of a Rust type") {
			t.Errorf("the schema %s gives %v", name, err)
		}
	}
}
