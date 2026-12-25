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
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

func inputOf(openapi string) GenerateInput {
	return GenerateInput{Name: "memo-chart", Kind: "chart", OpenapiSpec: openapi}
}

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const (
		about = `info:
  title: memo
  version: 0.1.0
`
		wrongKeys = about + `components:
  schemas:
    Spec:
      properties:
        baseDir:
          type: string
        image:
          type: string
        rest_addr:
          type: string
          default: "{baseDir}:80"
          x-listen-protocol: TCP
        token:
          type: string
          x-secret: true
          default: opensesame
        word:
          type: string
          x-required-when:
            equals: a
            key: rest_addr
`
		wrongDocument = `info:
  title: Memo Spec Schema
components:
  schemas:
    Spec:
      properties:
        rest_addr:
          type: string
          x-listen-protocol: HTTP
        size:
          type: integer
          default: 1
          x-listen-protocol: TCP
`
	)

	for name, test := range map[string]struct {
		openapi string
		want    []string
	}{
		"wrong keys": {wrongKeys, []string{
			`openapi:10: config key "image" clashes with the values key chart-gen writes itself, rename the config key`,
			`openapi:19: config key "token" carries x-secret and a default, a secret has no default because git holds no secret`,
			`openapi:24: config key "word" waits on "rest_addr", whose default names another key, the chart cannot read the choice`,
			`openapi:14: config key "rest_addr" is an address on which the program listens and its default names another key, the chart cannot read the port, so write the complete address`,
			`openapi:7: the program listens on an address and has no setting healthAddr, Kubernetes asks /healthz and /readyz there, so add the setting with the default 0.0.0.0:8081 and x-listen-protocol: TCP, and answer both paths`,
		}},
		"a wrong document": {wrongDocument, []string{
			`openapi:2: info.title "Memo Spec Schema" is no name of a program, the title names the container and the image, so use at most 63 lower case letters, digits and dashes`,
			`openapi:1: info.version is missing, the version of the program is the version of the chart and the tag of the image`,
			`openapi:9: x-listen-protocol "HTTP" is no protocol, the protocols are TCP and UDP`,
			`openapi:13: x-listen-protocol needs type: string without enum, without format and without x-secret, an address is a plain text such as 0.0.0.0:7777`,
		}},
		"the schema": {about + "components:\n  schemas:\n    Word: {}\n", []string{
			`openapi:5: looking up components.schemas.Spec: no Spec schema, nothing decides the config keys`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			input := inputOf(test.openapi)

			_, build := generate(input)

			answer, err := NewHandlers().Generate(context.Background(), input)
			if err != nil {
				t.Fatalf("the check answers no refusal: %v", err)
			}

			refusaltest.CheckAgainstTheBuild(t, map[string]string{refusal.OpenAPI: test.openapi}, build, answer.Refusals, test.want...)
		})
	}
}

func TestTheChartNeedsNothingBesideTheDocumentOfTheConfig(t *testing.T) {
	input := inputOf(programtest.Read(t, "../../demo/memo", "zz_generated_config_spec.yaml"))
	input.SrcDir = filepath.Join(t.TempDir(), "missing", "chart")

	out, err := NewHandlers().Generate(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Files) != 4 || out.Reads == nil || len(out.Reads) != 0 {
		t.Errorf("got %d files and the list of read files %v", len(out.Files), out.Reads)
	}
}

func TestACellOfAnotherKindOrWithoutANameIsRefusedByName(t *testing.T) {
	document := programtest.Read(t, "../../demo/memo", "zz_generated_config_spec.yaml")

	for want, input := range map[string]GenerateInput{
		`emitting "cli": chart-gen fills the chart cell only`: {Name: "memo", Kind: "cli", OpenapiSpec: document},
		"the name of the cell is empty, it names the chart":   {Kind: "chart", OpenapiSpec: document},
	} {
		if _, err := generate(input); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}
