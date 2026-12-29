// Copyright 2026 Alexandre Mahdhaoui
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

const asking = `types:
  Finding:
    line: integer
  LintAnswer:
    findings:
      list: Finding
  Level:
    enum:
      - high
  Picture:
    pixels: bytes
  Pass:
    code:
      type: string
      x-secret: true
controllers:
  Files:
    ports:
      - kind: callTool
        name: ForgeProgram
        adapters:
          - system
        spec:
          methods:
            - name: lint
              takes:
                - name: path
                  type: string
              answers: LintAnswer
            - name: test-run
          system:
            program: forge
            config:
              forge:
                type: string
                format: program
                default: forge
                description: Program forge that answers the questions
    methods:
      lint:
        input: Finding
`

func TestAPortWithToolsNamesItsProgramAndItsTools(t *testing.T) {
	spec, err := controllers.Parse([]byte(asking))
	if err != nil {
		t.Fatal(err)
	}

	want := []controllers.ToolPort{{
		Name: "ForgeProgram",
		Tools: []controllers.ConcreteMethod{
			{
				Name:    "lint",
				Takes:   []controllers.ConcreteArgument{{Name: "path", Shape: controllers.Shape{Kind: controllers.String}}},
				Answers: &controllers.Shape{Kind: controllers.Named, Type: "LintAnswer"},
			},
			{Name: "test-run"},
		},
		Program: "forge",
		Config: map[string]cellmanifest.ConfigField{
			"forge":     {Type: "string", Format: "program", Default: "forge", Description: "Program forge that answers the questions"},
			"timeLimit": {Type: "duration", Wiring: "timeLimit", Description: "Longest time of one call of a tool of ForgeProgram"},
		},
	}}

	if !reflect.DeepEqual(spec.ToolPorts, want) {
		t.Fatalf("got  %+v\nwant %+v", spec.ToolPorts, want)
	}

	if got := spec.TypesOfTools(); !reflect.DeepEqual(got, map[string]bool{"LintAnswer": true, "Finding": true}) {
		t.Errorf("the types of the tools are %v", got)
	}
}

func TestAPortWithToolsThatDoesNotFitIsRefusedByName(t *testing.T) {
	block := asking[strings.Index(asking, "          system:\n"):strings.Index(asking, "    methods:\n      lint")]

	for name, test := range map[string]struct{ find, replace, want string }{
		"no adapters":                        {"        adapters:\n          - system\n", "", "adapters is a list with the one name system"},
		"another adapter":                    {"          - system\n", "          - memory\n", "adapters is a list with the one name system"},
		"an unknown key of the spec":         {"          system:\n", "          linux: a\n          system:\n", `spec: unknown key "linux", the keys are methods, system`},
		"no block of the adapter":            {block, "", `adapter "system": its block in spec is missing, the block has the keys program and config`},
		"an unknown key of the block":        {"            program: forge\n", "            program: forge\n            timeLimit: 3\n", `adapter "system": unknown key "timeLimit", the keys are config, program`},
		"a program without its entry":        {"program: forge\n", "program: other\n", `adapter "system": program is "other" and config holds forge, program names the one entry of config`},
		"a program with a taken name":        {"program: forge\n            config:\n              forge:\n", "program: timeLimit\n            config:\n              timeLimit:\n", `adapter "system": config "timeLimit": the adapter has a setting with this name already, choose another name`},
		"a program that is a directory":      {"format: program", "format: directory", `config "forge": it needs format: program`},
		"a program without a format":         {"                format: program\n", "", `config "forge": it needs format: program`},
		"a tool in another form":             {"name: test-run", "name: Test run", `method 1: its name is "Test run", the name of a tool starts with a lowercase letter and holds letters, digits, - and _`},
		"two tools with one name in Rust":    {"name: test-run", "name: test-run\n            - name: testRun", `"test-run" and "testRun" both have the name test_run in Rust`},
		"two tools with one name of a type":  {"name: test-run", "name: lint2\n            - name: lint_2", `"lint2" and "lint_2" both give the name Lint2 to a type in Rust and to a method in Go`},
		"a tool with a word of Rust":         {"name: test-run", "name: match", `the method "match" is reserved, Rust has a meaning for this name`},
		"an argument that holds bytes":       {"type: string\n              answers", "type: Picture\n              answers", `lint: argument "path": it holds bytes, and JSON has no form for them`},
		"an answer that holds bytes":         {"answers: LintAnswer", "answers: Picture", "lint: answers: it holds bytes, and JSON has no form for them"},
		"an answer that holds a secret":      {"answers: LintAnswer", "answers: Pass", "lint: answers: it holds x-secret, and the message of a wrong answer shows a part of the answer"},
		"an answer that holds personal data": {"    line: integer\n", "    line:\n      type: integer\n      personalData: true\n", "lint: answers: it holds personalData, and the message of a wrong answer shows a part of the answer"},
		"an answer that is a list":           {"answers: LintAnswer", "answers:\n                list: Finding", "lint: answers: it is list of Finding, a tool answers a type with fields or string"},
		"an answer that is a list of text":   {"answers: LintAnswer", "answers: Level", "lint: answers: it is Level, a tool answers a type with fields or string"},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(asking, test.find) {
				t.Fatalf("the declaration holds no %q", test.find)
			}

			_, err := controllers.Parse([]byte(strings.Replace(asking, test.find, test.replace, 1)))
			if err == nil || !strings.Contains(err.Error(), `callTool port "ForgeProgram": `) || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}
