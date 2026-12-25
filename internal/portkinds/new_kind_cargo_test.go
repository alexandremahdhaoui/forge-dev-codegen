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

package portkinds

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func overlayOfTheNewKinds(t *testing.T) string {
	t.Helper()

	here, err := filepath.Abs(".")
	if err != nil {
		t.Fatalf("finding the package directory: %v", err)
	}

	replaced := map[string]string{}
	source := filepath.Join(here, "testdata", "newkind")

	err = filepath.WalkDir(source, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		relative, err := filepath.Rel(source, file)
		replaced[filepath.Join(here, relative)] = file

		return err
	})
	if err != nil {
		t.Fatalf("listing the new kinds: %v", err)
	}

	body, err := json.Marshal(map[string]interface{}{"Replace": replaced})
	if err != nil {
		t.Fatalf("writing the overlay: %v", err)
	}

	file := filepath.Join(t.TempDir(), "overlay.json")
	writeFile(t, file, string(body))

	return file
}

func TestANewKindDirectoryReachesAProgramWithNoOtherChange(t *testing.T) {
	program, err := filepath.Abs(filepath.Join("testdata", "newkindprogram"))
	if err != nil {
		t.Fatal(err)
	}

	binary := filepath.Join(t.TempDir(), "probe.test")
	if out, err := exec.Command("go", "test", "-c", "-vet=off", "-overlay", overlayOfTheNewKinds(t), "-o", binary, "./probe").CombinedOutput(); err != nil {
		t.Fatalf("building the probe beside two new kind directories: %v\n%s", err, out)
	}

	probe := exec.Command(binary)
	probe.Env = append(os.Environ(), "NEW_KIND_PROGRAM="+program)

	if out, err := probe.CombinedOutput(); err != nil {
		t.Fatalf("a program with two new kind directories: %v\n%s", err, out)
	}
}
