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

package concretefunctions_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/concretefunctions"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const facts = `
kind: runConcreteFunctions
name: DirectoryFacts
adapters: [linux, memory]
spec:
  methods:
    - { name: canonical, takes: [{ name: path, type: string }], answers: string }
    - { name: forget }
  linux:
    target: linux
    config:
      root: { type: string, required: true, description: Directory that holds every path }
      depth: { type: integer, default: 3, description: Deepest directory }
`

func read(t *testing.T, declared string) (concretefunctions.Port, error) {
	t.Helper()

	raw, err := yaml.YAMLToJSON([]byte(declared))
	if err != nil {
		t.Fatal(err)
	}

	var spec layoutports.Spec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}

	return concretefunctions.Read(spec)
}

func TestADeclarationNamesFunctionsAndAdaptersAndNoLanguage(t *testing.T) {
	got, err := read(t, facts)
	if err != nil {
		t.Fatal(err)
	}

	want := concretefunctions.Port{
		Name: "DirectoryFacts",
		Methods: []concretefunctions.Method{
			{Name: "canonical", Takes: []concretefunctions.Argument{{Name: "path", Type: "string"}}, Answers: "string"},
			{Name: "forget"},
		},
		Adapters: []concretefunctions.Adapter{
			{Name: "linux", Target: "linux", Config: map[string]cellmanifest.ConfigField{
				"depth": {Type: "integer", Default: 3.0, Description: "Deepest directory"},
				"root":  {Type: "string", Required: true, Description: "Directory that holds every path"},
			}},
			{Name: "memory", Config: map[string]cellmanifest.ConfigField{}},
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestADeclarationThatDoesNotFitIsRefusedByName(t *testing.T) {
	for name, test := range map[string]struct{ find, replace, want string }{
		"no adapters":                          {"adapters: [linux, memory]\n", "", "it names no adapters"},
		"an adapter listed twice":              {"[linux, memory]", "[linux, linux]", `it lists the adapter "linux" twice`},
		"an adapter with two words":            {"[linux, memory]", "[linux, inMemory]", `adapter "inMemory": a name is one word of lowercase letters and digits`},
		"an adapter with the name of a key":    {"[linux, memory]", "[linux, methods]", `adapter "methods": a name is one word`},
		"a block of an unknown adapter":        {"  linux:\n", "  linus:\n", `spec: unknown key "linus", the keys are methods, linux, memory`},
		"a block that holds nothing":           {"    target: linux\n    config:\n      root: { type: string, required: true, description: Directory that holds every path }\n      depth: { type: integer, default: 3, description: Deepest directory }\n", "    {}\n", `adapter "linux": its block in spec holds nothing, leave the block out`},
		"an unknown key of a block":            {"    target: linux", "    crate: arboard", `adapter "linux": unknown key "crate", the keys are config, target`},
		"an unknown target":                    {"target: linux", "target: beos", `its target is "beos", the targets are linux, macos, windows`},
		"no methods":                           {"methods:\n    - { name: canonical, takes: [{ name: path, type: string }], answers: string }\n    - { name: forget }", "methods: []", "its spec names no methods"},
		"an unknown key of a method":           {"{ name: forget }", "{ name: forget, returns: string }", `method 1: unknown key "returns", the keys are answers, name, takes`},
		"a method in another form":             {"name: forget", "name: Forget", `method 1: its name is "Forget", a name is camel case`},
		"a method named open":                  {"name: forget", "name: open", `method 1: the name "open" is reserved for a file that every adapter has`},
		"a method named adapter":               {"name: forget", "name: adapter", `method 1: the name "adapter" is reserved`},
		"a method listed twice":                {"name: forget", "name: canonical", `method 1: the name "canonical" appears twice`},
		"an answer of an unknown type":         {"answers: string", "answers: text", `canonical: it answers "text", the types are boolean, bytes, optionalString, string, stringList, uint32, uint64`},
		"an argument of an unknown type":       {"name: path, type: string", "name: path, type: PathBuf", `canonical: argument "path": its type is "PathBuf", the types are`},
		"an argument without a type":           {"name: path, type: string", "name: path", `canonical: argument "path": its type is ""`},
		"an argument listed twice":             {"[{ name: path, type: string }]", "[{ name: path, type: string }, { name: path, type: string }]", `canonical: argument 1: the name "path" appears twice`},
		"an argument named adapter":            {"name: path, type", "name: adapter, type", `canonical: argument 0: the name "adapter" is reserved for the first parameter`},
		"a setting of an unknown type":         {"type: integer", "type: number", `adapter "linux": config "depth": its type is "number", the types are string, integer, boolean, duration`},
		"a setting in another form":            {"      depth:", "      max_depth:", `config "max_depth": the name is not camel case`},
		"a setting without a description":      {", description: Deepest directory", "", `config "depth": it has no description`},
		"a setting without a value":            {"default: 3, ", "", `config "depth": it carries required: true or a default, exactly one of them`},
		"a setting with two answers":           {"required: true, ", "required: true, default: /, ", `config "root": it carries required: true or a default, exactly one of them`},
		"a required setting that is no text":   {"type: integer, default: 3", "type: integer, required: true", `config "depth": it is required and of type integer, only a string is required`},
		"a secret with a default":              {"type: string, required: true", "type: string, secret: true, default: a", `config "root": it is a secret with a default, git holds no secret`},
		"a required setting that says nothing": {"required: true", "required: false", `config "root": key "required" is false`},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(facts, test.find) {
				t.Fatalf("the declaration holds no %q", test.find)
			}

			_, err := read(t, strings.Replace(facts, test.find, test.replace, 1))
			if err == nil || !strings.HasPrefix(err.Error(), `runConcreteFunctions port "DirectoryFacts": `) || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}
