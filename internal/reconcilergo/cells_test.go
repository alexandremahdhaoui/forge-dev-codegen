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

func TestTheFilesOfTheCellAreEveryFileThatChangesItsAnswer(t *testing.T) {
	options := programWith(t, map[string]string{
		"go.mod":                  "module example.org/demo\n",
		"config/crd/website.yaml": websiteDefinition,
	})

	files, err := FilesOf(options.SrcDir)
	if err != nil {
		t.Fatal(err)
	}

	got := []string{}

	for _, file := range files {
		relative, err := filepath.Rel(filepath.Join(options.SrcDir, "..", "..", ".."), file)
		if err != nil {
			t.Fatal(err)
		}

		got = append(got, relative)
	}

	if want := []string{"config/crd/website.yaml", "go.mod"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestALinterGetsTheReconcilersOnlyWhenTheCellExists(t *testing.T) {
	for cell, want := range map[string][]string{
		Place + "/forge-dev.yaml":                           {Place + "/zz_generated.website_reconciler.go"},
		"internal/controller/notecontroller/forge-dev.yaml": nil,
	} {
		options := programWith(t, map[string]string{"controllers.yaml": websiteDocument, cell: "kind: reconciler\n"})

		files, findings, err := CheckProgram(filepath.Join(options.SrcDir, "..", "..", ".."))
		if err != nil || len(findings) > 0 || !slices.Equal(files, want) {
			t.Errorf("%s: got %q %v %v, want %q", cell, files, findings, err, want)
		}
	}
}

func TestTheTypesOfAKindStandInThePackageOfItsVersion(t *testing.T) {
	for name, content := range generate(t, websiteDocument) {
		if strings.HasSuffix(name, "_reconciler.go") && !strings.Contains(content, `"example.org/demo/internal/types/v1types"`) {
			t.Errorf("%s does not use the types of the version\n%s", name, content)
		}
	}

	for name, content := range generate(t, parkingDocument) {
		if strings.HasSuffix(name, "_reconciler.go") && !strings.Contains(content, `"example.org/demo/internal/types/carparktypes"`) {
			t.Errorf("%s does not use the types of the program\n%s", name, content)
		}
	}
}
