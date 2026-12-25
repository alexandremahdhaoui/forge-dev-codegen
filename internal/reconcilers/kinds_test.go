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
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const demoWithKubernetes = "../../demo/website"

var typeOrMarker = regexp.MustCompile(`(?m)^(//\s*\+genclient:nonNamespaced)\s*$|^type ([A-Z][A-Za-z0-9]*) struct`)

func directoryOfKubernetesTypes(t *testing.T) string {
	t.Helper()

	command := exec.Command("go", "mod", "download", "-json", "k8s.io/api")
	command.Dir = demoWithKubernetes
	command.Env = append(os.Environ(), "GOWORK=off")

	answer, err := command.Output()
	if err != nil {
		t.Fatalf("finding k8s.io/api of %s: %v\n%s", demoWithKubernetes, err, answer)
	}

	module := struct{ Dir string }{}
	if err := json.Unmarshal(answer, &module); err != nil {
		t.Fatal(err)
	}

	return module.Dir
}

func TestTheListOfKindsOutsideOfNamespacesFollowsTheMarkersOfKubernetes(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(directoryOfKubernetesTypes(t), "*", "*", "types*.go"))
	if err != nil || len(files) < 50 {
		t.Fatalf("got %d files with types: %v", len(files), err)
	}

	var marked, types []string

	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}

		outside := false

		for _, found := range typeOrMarker.FindAllStringSubmatch(string(content), -1) {
			if found[1] != "" {
				outside = true
				continue
			}

			if types = append(types, found[2]); outside {
				marked = append(marked, found[2])
			}

			outside = false
		}
	}

	withoutList := func(kind string) bool { return !slices.Contains(types, kind+"List") }

	slices.Sort(marked)
	want := slices.DeleteFunc(slices.Compact(marked), withoutList)

	if got := slices.Sorted(slices.Values(kindsOutsideOfNamespaces)); !slices.Equal(got, want) {
		t.Errorf("kindsOutsideOfNamespaces holds\n%s\nand Kubernetes marks\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
