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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargotest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
)

func writeSampleCrate(t *testing.T, table Table) (string, int) {
	t.Helper()

	root := t.TempDir()
	library := ""
	cases := "#![allow(clippy::pedantic)]\n"
	crates := []string{}
	count := 0

	for _, name := range table.Names() {
		s, err := sampleOf(table, name)
		if err != nil {
			t.Fatalf("resolving a sample of %s: %v", name, err)
		}

		files, err := s.rustFiles()
		if err != nil {
			t.Fatalf("rendering a sample of %s: %v", name, err)
		}

		for file, content := range files {
			writeFile(t, filepath.Join(root, "src", s.module(), file), content)
		}

		library += "pub mod " + s.module() + ";\n"
		cases += s.rustCases()
		count += len(s.kind.cases)
		crates = append(crates, s.crates()...)
	}

	slices.Sort(crates)

	manifest := "[workspace]\n\n[package]\nname = \"sample-crate\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\nthiserror = \"2.0.20\"\n"

	for _, name := range slices.Compact(crates) {
		version, known := crateVersions[name]
		if !known {
			t.Fatalf("the sample crate knows no version of %s, add it to crateVersions", name)
		}

		manifest += name + " = " + version + "\n"
	}

	writeFile(t, filepath.Join(root, "Cargo.toml"), manifest+"\n[dev-dependencies]\nmockall = \"0.15.0\"\n")
	logs, err := observability.RustLogs(sampleHeader, false, false)
	if err != nil {
		t.Fatal(err)
	}

	writeFile(t, filepath.Join(root, "src", "types", "logs.rs"), logs)
	writeFile(t, filepath.Join(root, "src", "lib.rs"), library+"pub mod types {\n    pub mod logs;\n}\n")
	writeFile(t, filepath.Join(root, "tests", "cases.rs"), cases)

	return root, count
}

func runCargo(t *testing.T, root string, args ...string) string {
	t.Helper()

	cargotest.ShareLibraries(t, root, args[0])

	cmd := exec.Command("cargo", args...)
	cmd.Dir = root

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("cargo %s: %v\n%s", strings.Join(args, " "), err, out)
	}

	return string(out)
}

func TestEveryCaseOfEveryKindOfAServerHoldsAgainstTheGeneratedRustAdapter(t *testing.T) {
	t.Parallel()

	embedded, err := Embedded()
	if err != nil {
		t.Fatalf("reading the embedded table: %v", err)
	}

	for name, table := range map[string]Table{
		"the kinds of the program":        embedded.ofServers(),
		"the kinds of the test directory": loaded(t, os.DirFS("testdata/newkind")),
	} {
		t.Run(name, func(t *testing.T) {
			root, count := writeSampleCrate(t, table)

			runCargo(t, root, "clippy", "--all-targets", "--", "-D", "warnings")

			out := runCargo(t, root, "test", "--test", "cases")
			if want := fmt.Sprintf("test result: ok. %d passed", count); !strings.Contains(out, want) {
				t.Fatalf("cargo never reported %q, so some cases did not run\n%s", want, out)
			}
		})
	}
}
