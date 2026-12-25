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
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

func TestEachMistakeInTheConfigIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const wrongCommands = `
name: demo
kind: cli
layout:
  commands:
    - name: greet
    - description: Say goodbye
    - stop
`

	for config, want := range map[string][]string{
		wrongCommands:                          {`config:7: entry 1 has no name`, `config:8: entry 2 is not an object`},
		"name: demo\nkind: cli\nlayout: {}\n":  {`config:3: at least one command is required`},
		"name: demo\nkind: rest\n":             {`config:2: emitting "rest": cli-go-cobra fills the cli cell only`},
		"kind: cli\nname: a\nlanguage: rust\n": {`config:3: emitting for "rust": cli-go-cobra generates go only`},
	} {
		refusaltest.CheckInput(t, GenerateInput{}, map[string]string{refusal.Config: config}, generate, NewHandlers().Generate,
			func(output *GenerateOutput) []Refusal { return output.Refusals }, want...)
	}
}
