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

package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

const (
	demo    = "../../demo/memo/e2e"
	service = "../../internal/vectorsrust/testdata/greeter/tests"
)

func inputOf(t *testing.T, name, directory, file string) GenerateInput {
	t.Helper()

	document, err := os.ReadFile(filepath.Join(directory, file))
	if err != nil {
		t.Fatalf("reading the document: %v", err)
	}

	return GenerateInput{Name: name, Kind: "vectors", Language: "rust", WiringSpec: string(document), SrcDir: directory}
}

func TestTheDocumentDecidesBetweenTheVectorsOfAServiceAndTheCasesOfATool(t *testing.T) {
	for want, input := range map[string]GenerateInput{
		"zz_generated_cases.rs":   inputOf(t, "memo", demo, "cases.yaml"),
		"zz_generated_vectors.rs": inputOf(t, "greeter", service, "vectors.yaml"),
	} {
		out, err := NewHandlers().Generate(context.Background(), input)
		if err != nil {
			t.Fatalf("generating %s: %v", want, err)
		}

		if len(out.Files) != 1 || out.Files[0].Path != want {
			t.Fatalf("got the files %+v, want %s", out.Files, want)
		}

		if !slices.Contains(out.Reads, "../controllers.yaml") {
			t.Errorf("a change in controllers.yaml does not build %s again, the list holds %q", want, out.Reads)
		}
	}
}

func TestEveryInputThatTheGeneratorDoesNotReadIsRefusedByName(t *testing.T) {
	for want, change := range map[string]func(*GenerateInput){
		"vectors-rust fills the vectors cell only":                         func(input *GenerateInput) { input.Kind = "hexagonal" },
		"vectors-rust generates rust only":                                 func(input *GenerateInput) { input.Language = "go" },
		"wiring.specPath names no file":                                    func(input *GenerateInput) { input.WiringSpec = "" },
		"each driver names its own document":                               func(input *GenerateInput) { input.OpenapiSpec = "openapi: 3.1.0" },
		"proto have no meaning here":                                       func(input *GenerateInput) { input.ProtoSpec = "syntax = \"proto3\";" },
		"layout.crateDir has no meaning here":                              func(input *GenerateInput) { input.Layout = map[string]interface{}{"restCell": "rest", "crateDir": "."} },
		"holds U+202E, a character that changes the direction of the text": func(input *GenerateInput) { input.Name = "a\u202eb" },
	} {
		input := inputOf(t, "greeter", service, "vectors.yaml")
		change(&input)

		if _, err := generate(input); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

func checkRefusals(t *testing.T, input GenerateInput, config string, want ...string) {
	t.Helper()

	_, build := generate(input)

	answer, err := NewHandlers().Generate(context.Background(), input)
	if err != nil {
		t.Fatalf("the check answers no refusal: %v", err)
	}

	refusaltest.CheckAgainstTheBuild(t, map[string]string{refusal.Wiring: input.WiringSpec, refusal.Config: config}, build, answer.Refusals, want...)
}

func TestEachMistakeInTheVectorsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const wrongKeys = `
cases:
  - case: a_vector
    operation: createGreeting
    replies: 1
  - operation: createGreeting
  - case: A Vector
    operation: createGreeting
`

	const wrongCases = `
cases:
  - case: an_unknown_operation
    operation: greet
    expectedStatus: 200
  - case: a_wrong_field
    operation: createGreeting
    expectedStatus: 400
    expectedError: requestNotValid
    expectedErrorSubstring: name
    input:
      nam: Ada
  - case: a_status_in_an_rpc
    operation: grpc_Open
    expectedStatus: 200
  - case: an_unknown_error
    operation: grpc_Open
    expectedError: Missing
    input:
      host:
        name: Ada
      mood: MOOD_CALM
`

	for name, test := range map[string]struct {
		wiring, config string
		want           []string
	}{
		"three keys": {wrongKeys, "", []string{
			`wiring:5: unknown key "replies"`,
			`wiring:6: vector 2 has no case, the key case names the test`,
			`wiring:7: vector "A Vector": the name gives no function of Rust, use lowercase letters, digits and underscores`,
		}},
		"values of another type": {"cases:\n  - case: 5\n  - case: a_text_as_a_status\n    operation: createGreeting\n    expectedStatus: a\n  - a\n", "", []string{
			`wiring:2: key "case" holds a number, it takes a text, so put it in quotes`,
			`wiring:5: key "expectedStatus" holds a text, it takes a whole number`,
			`wiring:6: vector 3 has no case, the key case names the test`,
		}},
		"four vectors": {wrongCases, "", []string{
			`wiring:4: no driver serves greet, the operations are countGreeting, createGreeting, dropGreeting, grpc_Close, grpc_List, grpc_Measure, grpc_Open, listGreetings, watchGreeting`,
			`wiring:11: input: no field has the name "nam", the fields are guests, mood, name, nicknames, place, remark, scores, tags`,
			`wiring:15: an rpc has no expectedStatus, use expectedError for a refusal`,
			`wiring:18: expectedError "Missing" is no error of controllers.yaml and no error of the driver, the errors are callerIsUnknown, callsAreTooMany, greetingIsOfAnother, greetingIsUnknown, nameIsRefused, nameIsTaken, requestNotValid`,
		}},
		"the layout": {wrongKeys, "layout:\n  crateDir: a\n  restCell: rest\n", []string{
			`config:2: layout.crateDir has no meaning here, the drivers in src/driver say everything`,
			`config:3: layout.restCell has no meaning here, the drivers in src/driver say everything`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			input := inputOf(t, "greeter", service, "vectors.yaml")
			input.WiringSpec = test.wiring

			if err := yaml.Unmarshal([]byte(test.config), &input); err != nil {
				t.Fatalf("reading the config: %v", err)
			}

			checkRefusals(t, input, test.config, test.want...)
		})
	}
}

func TestEachMistakeInTheCasesIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const wrongCases = `
an_unknown_flag:
  run:
    - show
    - --colour
  expect:
    exit: 1
an_unknown_key:
  run:
    - show
  expect:
    exits: 1
a_misspelled_place:
  run:
    - show
  expect:
    stdout: "{memoDri}/a"
`

	root := programtest.CopyFiles(t, "../../demo/memo", "Cargo.toml", "controllers.yaml", "e2e/cases.yaml", "e2e/forge-dev.yaml", "src/driver/cli/cli.yaml", "src/driver/cli/forge-dev.yaml", "src/driver/rest/forge-dev.yaml", "zz_generated_config_spec.yaml")

	unsaved := inputOf(t, "memo", filepath.Join(root, "e2e"), "cases.yaml")
	unsaved.WiringSpec = wrongCases

	checkRefusals(t, unsaved, "",
		`wiring:5: case "an_unknown_flag": run holds "--colour", the flags of the command show are --config-file, --home-dir, --inject-errors, --memo-dir, --memos-storage, --memos-storage-memory-capacity, --memos-storage-sqlite-create-missing-tables, --memos-storage-sqlite-path, --state-dir, its arguments are title`,
		`wiring:12: unknown key "exits", the keys are exit, files, modes, stderr, stdout`,
		`wiring:17: case "a_misspelled_place": "{memoDri}/a" holds {memoDri}, which is no place, the places are {homeDir}, {memoDir}, {stateDir}`,
	)
}

func TestAnUnsavedChangeOfTheCasesGivesTheCasesOfTheNewText(t *testing.T) {
	input := inputOf(t, "memo", demo, "cases.yaml")
	input.WiringSpec += "\na_case_that_nobody_saved:\n  run:\n    - show\n  expect:\n    exit: 1\n"

	out, err := NewHandlers().Generate(context.Background(), input)
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	if len(out.Files) != 1 || !strings.Contains(out.Files[0].Content, "a_case_that_nobody_saved") {
		t.Fatalf("the unsaved case is missing in the answer: %+v", out.Refusals)
	}
}

func TestCasesInAnotherFileAreRefusedInTheConfigOfTheCell(t *testing.T) {
	root := programtest.CopyFiles(t, "../../demo/memo", "Cargo.toml", "controllers.yaml", "e2e/cases.yaml", "e2e/forge-dev.yaml", "src/driver/cli/cli.yaml", "src/driver/cli/forge-dev.yaml", "src/driver/rest/forge-dev.yaml", "zz_generated_config_spec.yaml")
	programtest.Change(t, root, "e2e/forge-dev.yaml", "./cases.yaml", "./other.yaml")

	checkRefusals(t, inputOf(t, "memo", filepath.Join(root, "e2e"), "cases.yaml"), "name: memo\nwiring:\n  specPath: ./other.yaml\n",
		`config:3: reading the cases: wiring.specPath names ./other.yaml, and the coverage linter reads only e2e/cases.yaml, so name this file`,
	)
}

func TestAMistakeInAnotherCellNeverPointsIntoTheVectors(t *testing.T) {
	root := programtest.Copy(t, "../../internal/vectorsrust/testdata/greeter")
	programtest.Change(t, root, "src/driver/rest/forge-dev.yaml", "Greeting.create", "Greeting.creat")

	out, err := NewHandlers().Generate(context.Background(), inputOf(t, "greeter", filepath.Join(root, "tests"), "vectors.yaml"))
	if err == nil || !strings.Contains(err.Error(), "reading src/driver/rest: ") {
		t.Fatalf("wanted an error that names the other cell, got %+v and %v", out, err)
	}
}
