// Copyright 2024 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package controllers_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const facts = `
types:
  Path:
    text: string
controllers:
  Place:
    ports:
      - kind: runConcreteFunctions
        name: DirectoryFacts
        adapters:
          - linux
          - memory
        spec:
          methods:
            - name: canonical
              takes:
                - name: path
                  type:
                    list: Path
              answers:
                optional: string
            - name: forget
          linux:
            target: linux
            config:
              root:
                type: string
                format: directory
                description: Directory that holds every path
              depth:
                type: integer
                default: 3
                description: Deepest directory
              token:
                type: string
                x-secret: true
                description: Token
    methods:
      count:
        input: Path
`

func TestAPortWithConcreteFunctionsUsesTheWordsOfTypesAndSettings(t *testing.T) {
	spec, err := controllers.Parse([]byte(facts))
	if err != nil {
		t.Fatal(err)
	}

	path, text := controllers.Shape{Kind: controllers.Named, Type: "Path"}, controllers.Shape{Kind: controllers.String}

	want := []controllers.ConcretePort{{
		Name: "DirectoryFacts",
		Methods: []controllers.ConcreteMethod{
			{
				Name:    "canonical",
				Takes:   []controllers.ConcreteArgument{{Name: "path", Shape: controllers.Shape{Kind: controllers.List, Item: &path}}},
				Answers: &controllers.Shape{Kind: controllers.Optional, Item: &text},
			},
			{Name: "forget"},
		},
		Adapters: []controllers.ConcreteAdapter{
			{Name: "linux", Target: "linux", Config: map[string]cellmanifest.ConfigField{
				"depth": {Type: "integer", Default: 3.0, Description: "Deepest directory"},
				"root":  {Type: "string", Required: true, Description: "Directory that holds every path", Format: "directory"},
				"token": {Type: "string", Required: true, Secret: true, Description: "Token"},
			}},
			{Name: "memory", Config: map[string]cellmanifest.ConfigField{}},
		},
	}}

	if !reflect.DeepEqual(spec.ConcretePorts, want) {
		t.Fatalf("got  %+v\nwant %+v", spec.ConcretePorts, want)
	}
}

func TestAPortWithConcreteFunctionsThatDoesNotFitIsRefusedByName(t *testing.T) {
	block := facts[strings.Index(facts, "            target: linux"):strings.Index(facts, "    methods:\n      count")]
	methods := facts[strings.Index(facts, "methods:\n            - "):strings.Index(facts, "          linux:\n")]

	for name, test := range map[string]struct{ find, replace, want string }{
		"no adapters":                          {"        adapters:\n          - linux\n          - memory\n", "", "it names no adapters"},
		"an adapter listed twice":              {"- memory", "- linux", `it lists the adapter "linux" twice`},
		"an adapter with two words":            {"- memory", "- inMemory", `adapter "inMemory": a name is one word of lowercase letters and digits`},
		"an adapter with the name of a key":    {"- memory", "- methods", `adapter "methods": a name is one word`},
		"a block of an unknown adapter":        {"          linux:\n", "          linus:\n", `spec: unknown key "linus", the keys are methods, linux, memory`},
		"a block that holds nothing":           {block, "            {}\n", `adapter "linux": its block in spec holds nothing, leave the block out`},
		"an unknown key of a block":            {"            target: linux", "            crate: arboard", `adapter "linux": unknown key "crate", the keys are config, directory, target`},
		"an unknown target":                    {"target: linux", "target: beos", `its target is "beos", the targets are linux, macos, windows`},
		"no methods":                           {methods, "methods: []\n", "its spec names no methods"},
		"an unknown key of a method":           {"- name: forget", "- name: forget\n              returns: string", `method 1: unknown key "returns", the keys are answers, name, takes`},
		"a method in another form":             {"name: forget", "name: Forget", `method 1: its name is "Forget", a name is camel case`},
		"a method named open":                  {"name: forget", "name: open", `method 1: the name "open" is reserved for a file that every adapter has`},
		"a method named adapter":               {"name: forget", "name: adapter", `method 1: the name "adapter" is reserved`},
		"a method listed twice":                {"name: forget", "name: canonical", `method 1: the name "canonical" appears twice`},
		"a method with a word of Rust":         {"name: forget", "name: match", `the method "match" is reserved, Rust has a meaning for this name`},
		"an answer of an unknown type":         {"answers:\n                optional: string", "answers: optionalString", `canonical: answers: "optionalString" is not a type, a type is one of string, integer, number, boolean, bytes or a name below types`},
		"an answer of an undeclared type":      {"optional: string", "list: Paths", `canonical: answers: Paths is not a type, the types are Path`},
		"an answer with an unknown wrapper":    {"optional: string", "set: string", `canonical: answers: unknown key "set", the keys are list, map, optional`},
		"an argument of an unknown type":       {"type:\n                    list: Path", "type: PathBuf", `canonical: argument "path": PathBuf is not a type, the types are Path`},
		"an argument without a type":           {"\n                  type:\n                    list: Path", "", `canonical: argument "path": it has no type`},
		"an argument listed twice":             {"list: Path\n", "list: Path\n                - name: path\n                  type: string\n", `canonical: argument 1: the name "path" appears twice`},
		"an argument named adapter":            {"- name: path", "- name: adapter", `canonical: argument 0: the name "adapter" is reserved for the first parameter`},
		"a directory declared twice":           {"            config:\n              root:", "            directory: homeDir\n            config:\n              directory:", `adapter "linux": it names directory twice, as a key of its block and below config`},
		"a setting of an unknown type":         {"type: integer", "type: number", `adapter "linux": config "depth": its type is "number", the types are string, integer, boolean`},
		"a setting in another form":            {"      depth:", "      max_depth:", `config "max_depth": the name is not camel case`},
		"a setting without a description":      {"\n                description: Deepest directory", "", `config "depth": it has no description`},
		"a required setting that is no text":   {"\n                default: 3", "", `config "depth": it has no default, and only a string goes without one`},
		"a secret with a default":              {"x-secret: true", "x-secret: true\n                default: a", `config "token": it carries x-secret and a default, git holds no secret`},
		"another word for a secret":            {"x-secret: true", "secret: true", `config "token": unknown key "secret", the keys are default, description, format, type, x-secret`},
		"another word for a missing default":   {"root:\n", "root:\n                required: true\n", `config "root": unknown key "required"`},
		"a format that no port kind knows":     {"format: directory", "format: file", `config "root": format "file" generates nothing`},
		"a format of a setting without a path": {"format: directory", "format: duration", `config "root": format "duration" generates nothing here, the formats are directory, program`},
		"a directory that is no text":          {"root:\n                type: string", "root:\n                type: integer", `config "root": format directory needs type: string and no enum`},
		"a secret directory":                   {"format: directory", "format: directory\n                x-secret: true", `config "root": x-secret needs type: string without enum and without format`},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(facts, test.find) {
				t.Fatalf("the declaration holds no %q", test.find)
			}

			_, err := controllers.Parse([]byte(strings.Replace(facts, test.find, test.replace, 1)))
			if err == nil || !strings.Contains(err.Error(), `runConcreteFunctions port "DirectoryFacts": `) || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}
