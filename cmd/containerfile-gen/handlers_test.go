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
	const wrongLayout = `
name: demo
kind: delivery
layout:
  repo: ""
  binaries:
    - name: greet
    - kind: cli
    - stop
`

	const noBinaries = `
name: demo
kind: delivery
layout:
  repo: demo
`

	const wrongLanguage = `
kind: delivery
name: demo
language: ruby
layout:
  repo: demo
  binaries:
    - name: greet
`

	for config, want := range map[string][]string{
		wrongLayout: {
			`config:5: layout.repo is required; the build steps name the module by it`,
			`config:8: binaries entry 1 has no name`,
			`config:9: binaries entry 2 is not an object`,
		},
		noBinaries:                 {`config:4: at least one layout.binaries entry is required`},
		wrongLanguage:              {`config:4: selecting container base for "ruby": not supported`},
		"name: demo\nkind: rest\n": {`config:2: emitting "rest": containerfile-gen fills the delivery cell only`},
	} {
		refusaltest.CheckInput(t, GenerateInput{}, map[string]string{refusal.Config: config}, generate, NewHandlers().Generate,
			func(output *GenerateOutput) []Refusal { return output.Refusals }, want...)
	}
}
