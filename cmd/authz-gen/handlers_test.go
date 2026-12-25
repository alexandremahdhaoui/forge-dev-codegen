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

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

const smallSpec = `module: session
types:
  - name: account
  - name: character
    relations:
      - name: owner
        subjects:
          - account
`

func TestTheEngineFillsTheAuthzCellAndTheCombineCellOnly(t *testing.T) {
	_, err := generate(GenerateInput{Name: "svc", Kind: "hexagonal", WiringSpec: smallSpec})
	if err == nil {
		t.Fatal("the hexagonal kind must be refused")
	}

	if !strings.Contains(err.Error(), "authz-gen fills the authz and combine cells only") {
		t.Fatalf("the refusal %q never named both kinds", err)
	}

	out, err := generate(GenerateInput{Name: "svc", Kind: "authz", WiringSpec: smallSpec})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	if len(out.Files) != 4 {
		t.Fatalf("want four files, got %d", len(out.Files))
	}
}

func TestACombineCellWithoutACombineDocumentIsRefusedNamingTheFix(t *testing.T) {
	_, err := NewHandlers().Generate(context.Background(), GenerateInput{Name: "spec", Kind: "combine"})
	if err == nil {
		t.Fatal("an empty combine spec was accepted")
	}

	for _, want := range []string{`emitting the combined model of "spec"`, "combine.yaml", "wiring.specPath"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("the refusal %q never named %q", err, want)
		}
	}
}

func TestACombineDocumentThatDoesNotReadIsRefusedWithTheCellNamed(t *testing.T) {
	_, err := generate(GenerateInput{
		Name: "spec", Kind: "combine", WiringSpec: "modules: session\n",
	})
	if err == nil {
		t.Fatal("a module list that is a string was accepted")
	}

	for _, want := range []string{`emitting the combined model of "spec"`, "combine.yaml modules: expected a list"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("the refusal %q never named %q", err, want)
		}
	}
}

func TestACombineCellReadsItsModulesRelativeToTheCellDirectory(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name:       "demo-authz-combined",
		Kind:       "combine",
		SrcDir:     "../../demo/authz-gen/combined",
		WiringSpec: "modules:\n  - ../session/zz_generated_authz.json\n",
	})
	if err != nil {
		t.Fatalf("combining: %v", err)
	}

	if len(out.Files) != 4 {
		t.Fatalf("want four files, got %d", len(out.Files))
	}

	if len(out.Reads) != 3 || out.Reads[0] != "../session/zz_generated_authz.json" {
		t.Fatalf("a change in a file of the module builds nothing, the list holds %q", out.Reads)
	}

	for _, file := range out.Reads {
		if _, err := os.Stat(filepath.Join("../../demo/authz-gen/combined", file)); err != nil {
			t.Error(err)
		}
	}
}

func TestEveryAnsweredPathIsZzGeneratedAndStaysInsideTheCellDirectory(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), GenerateInput{Name: "svc", Kind: "authz", WiringSpec: smallSpec})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range out.Files {
		if !strings.HasPrefix(f.Path, "zz_generated") {
			t.Errorf("%s is not named zz_generated", f.Path)
		}
	}
}

func TestAModelWithoutAnAuthzDocumentIsRefusedNamingTheFix(t *testing.T) {
	_, err := NewHandlers().Generate(context.Background(), GenerateInput{Name: "svc", Kind: "authz"})
	if err == nil {
		t.Fatal("an empty wiring spec was accepted")
	}

	if !strings.Contains(err.Error(), "wiring.specPath") {
		t.Fatalf("the refusal %q never named wiring.specPath", err)
	}
}

func TestADocumentThatDoesNotValidateIsRefusedWithTheCellNamed(t *testing.T) {
	_, err := generate(GenerateInput{
		Name: "svc", Kind: "authz", WiringSpec: "module: Session\n",
	})
	if err == nil {
		t.Fatal("an upper case module name was accepted")
	}

	for _, want := range []string{`emitting the authz module of "svc"`, `module "Session" is not a lower case identifier`} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("the refusal %q never named %q", err, want)
		}
	}
}

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const wrongKeys = `
module: session
typs: a
types:
  - name: account
    relations: owner
`

	const wrongNames = `
module: Session
types:
  - name: account
  - name: account
references:
  - module: Billing
    types: []
`

	const wrongRelations = `
module: session
types:
  - name: account
  - name: character
    relations:
      - name: owner
        subjects:
          - account
          - person
      - name: editor
        expression: owner or writer
`

	const wrongVectors = `
module: session
types:
  - name: account
  - name: character
    relations:
      - name: owner
        subjects:
          - account
      - name: viewer
        expression: viewer
vectors:
  - name: the_owner_owns
    checks:
      - user: person:1
        relation: owner
        object: character
        expected: true
`

	const wrongSections = `
module: session
conditions:
  - name: by_day
    expression: " "
types:
  - name: account
  - name: character
    relations:
      - name: owner
        subjects:
          - person
vectors:
  - name: the_reader_reads
    checks:
      - relation: reader
        user: account:1
        object: character:1
        expected: true
`

	for name, test := range map[string]struct {
		kind, wiring string
		want         []string
	}{
		"two keys": {"authz", wrongKeys, []string{
			`wiring:3: reading authz.yaml typs: unknown key, write one of module, references, types, extends, conditions, vectors`,
			`wiring:6: reading authz.yaml types.account.relations: expected a list of relations, got a string`,
		}},
		"three names": {"authz", wrongNames, []string{
			`wiring:2: module "Session" is not a lower case identifier, use lower case letters, digits and underscores and start with a letter`,
			`wiring:5: type "account" is declared twice`,
			`wiring:7: references module "Billing" is not a lower case identifier`,
		}},
		"two relations": {"authz", wrongRelations, []string{
			`wiring:10: subject "person" names unknown type "person", declare it under types or name its module under references`,
			`wiring:12: expression "owner or writer" names unknown relation "writer" on type "character"`,
		}},
		"a cycle and a case": {"authz", wrongVectors, []string{
			`wiring:11: type "character" relation "viewer" is computed from itself, the cycle is viewer -> viewer, break it with direct subjects or a relation from another type`,
			`wiring:15: user "person:1" names unknown type "person"`,
			`wiring:17: object "character" is not type:id`,
		}},
		"a mistake in each section": {"authz", wrongSections, []string{
			`wiring:5: condition "by_day" has no expression, write the CEL expression it evaluates`,
			`wiring:12: subject "person" names unknown type "person", declare it under types or name its module under references`,
			`wiring:16: relation "reader" is not a relation of type "character"`,
		}},
		"two modules": {"combine", "modules:\n  - a.json\n  - b.json\n", []string{
			`wiring:2: combining "svc": reading the manifest a.json: open a.json: no such file or directory`,
			`wiring:3: combining "svc": reading the manifest b.json: open b.json: no such file or directory`,
		}},
		"the kind": {"rest", "", []string{
			`config:1: emitting "rest": authz-gen fills the authz and combine cells only`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			input := GenerateInput{Name: "svc", Kind: test.kind, WiringSpec: test.wiring}

			_, build := generate(input)

			answer, err := NewHandlers().Generate(context.Background(), input)
			if err != nil {
				t.Fatalf("the check answers no refusal: %v", err)
			}

			documents := map[string]string{refusal.Wiring: test.wiring, refusal.Config: "kind: " + test.kind}
			refusaltest.CheckAgainstTheBuild(t, documents, build, answer.Refusals, test.want...)
		})
	}
}
