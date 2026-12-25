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

package reconcilergo

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const cellOfReconcilers = "kind: reconciler\nlanguage: go\nwiring:\n  specPath: ../../../"

func twoCells(t *testing.T, ownFile, otherFile, otherDocument string) Options {
	t.Helper()

	return programWith(t, map[string]string{
		"go.mod":                  "module example.org/demo\n",
		"config/crd/website.yaml": websiteDefinition,
		ownFile:                   websiteDocument,
		otherFile:                 otherDocument,
		"internal/controller/democontroller/forge-dev.yaml":  cellOfReconcilers + ownFile + "\n",
		"internal/controller/othercontroller/forge-dev.yaml": cellOfReconcilers + otherFile + "\n",
	})
}

func TestTwoCellsNeverOwnTheSameObject(t *testing.T) {
	labels := strings.Join(strings.Split(websiteDocument, "\n")[:6], "\n") + "\n"

	for name, tc := range map[string]struct{ ownFile, otherFile, otherDocument, want string }{
		"two files": {
			"controllers.yaml", "other.yaml", labels,
			"controllers.yaml:2:5: the cell internal/controller/othercontroller already has a reconciler for Website in other.yaml:2. Repair: keep one of the two reconcilers",
		},
		"the own file has another name": {
			"own.yaml", "controllers.yaml", labels,
			"own.yaml:2:5: the cell internal/controller/othercontroller already has a reconciler for Website in controllers.yaml:2. Repair: keep one of the two reconcilers",
		},
		"one file for both": {
			"controllers.yaml", "controllers.yaml", websiteDocument,
			"controllers.yaml:2:5: the cell internal/controller/othercontroller already has a reconciler for Website in controllers.yaml:2. Repair: keep one of the two reconcilers",
		},
	} {
		options := twoCells(t, tc.ownFile, tc.otherFile, tc.otherDocument)

		if _, err := Generate([]byte(websiteDocument), options); err == nil || err.Error() != tc.want {
			t.Errorf("%s: want %s\ngot %v", name, tc.want, err)
		}

		reconcilers, findings, err := CheckProgram(filepath.Join(options.SrcDir, "..", "..", ".."))
		if err != nil || len(reconcilers) != 2 || reconcilers[0] != "internal/controller/democontroller/zz_generated.website_reconciler.go" || len(findings) != 1 || !strings.Contains(findings[0].String(), "already has a reconciler for Website in "+tc.ownFile+":2") {
			t.Errorf("%s: CheckProgram says %v %v", name, findings, err)
		}
	}
}

func TestTwoCellsWithDifferentObjectsGenerate(t *testing.T) {
	options := twoCells(t, "controllers.yaml", "other.yaml", strings.ReplaceAll(websiteDocument, "Website", "Shop"))

	if _, err := Generate([]byte(websiteDocument), options); err != nil {
		t.Fatal(err)
	}
}

func TestTheFilesOfACellAreEveryFileThatChangesItsAnswer(t *testing.T) {
	options := twoCells(t, "controllers.yaml", "other.yaml", strings.ReplaceAll(websiteDocument, "Website", "Shop"))
	root := filepath.Join(options.SrcDir, "..", "..", "..")

	files, err := FilesOf(options.SrcDir)
	if err != nil {
		t.Fatal(err)
	}

	got := []string{}

	for _, file := range files {
		relative, err := filepath.Rel(root, file)
		if err != nil {
			t.Fatal(err)
		}

		got = append(got, relative)
	}

	slices.Sort(got)

	want := []string{
		"config/crd/website.yaml", "controllers.yaml", "go.mod", "internal/controller/democontroller/forge-dev.yaml",
		"internal/controller/othercontroller/forge-dev.yaml", "other.yaml",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
