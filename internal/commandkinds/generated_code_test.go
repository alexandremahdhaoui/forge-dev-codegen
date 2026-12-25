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

package commandkinds_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/kindkeys"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
)

func outcomeOf(t *testing.T, files fs.FS, name string) string {
	t.Helper()

	table, err := portkinds.Load(files)
	if err != nil {
		return kindkeys.Refused + err.Error()
	}

	kind, _ := table.Kind(name)
	outcomes := []interface{}{}

	if _, written := table.WrittenIn(portkinds.Rust).Kind(name); written {
		ports, err := table.ResolveCommands(portkinds.Rust, cellOf(kind))
		if err != nil {
			return kindkeys.Refused + err.Error()
		}

		rendered, err := modulesOf(ports, "sample")
		if err != nil {
			return kindkeys.Refused + err.Error()
		}

		outcomes = append(outcomes, rendered, ports.Crates(), ports.Command("sample"), functionCases(kind), table.Owners(portkinds.Rust))
	}

	if _, written := table.WrittenIn(portkinds.Go).Kind(name); written {
		ports, err := table.ResolveCommands(portkinds.Go, cellOf(kind))
		if err != nil {
			return kindkeys.Refused + err.Error()
		}

		rendered, err := ports.GoFiles(portkinds.GoProgram{Header: goHeader, Module: moduleOfGo})
		if err != nil {
			return kindkeys.Refused + err.Error()
		}

		root := t.TempDir()
		goprogramtest.Write(t, root, "go.mod", "module "+moduleOfGo+"\n")

		missing := ""
		if err := ports.CheckLibraries(root); err != nil {
			missing = err.Error()
		}

		outcomes = append(outcomes, rendered, missing, ports.Command("sample"), goCases(kind), table.Owners(portkinds.Go))
	}

	outcome, err := json.Marshal(outcomes)
	if err != nil {
		t.Fatalf("writing the outcome of %s: %v", name, err)
	}

	return string(outcome)
}

func TestTheGoCodeOfTheCommandKindsHoldsNoCommentAndNoStepOfATest(t *testing.T) {
	table := embeddedTable(t).WrittenIn(portkinds.Go)

	ports, err := table.ResolveCommands(portkinds.Go, cellOf(kindsOf(table)...))
	if err != nil {
		t.Fatalf("resolving every kind of a command: %v", err)
	}

	files, err := ports.GoFiles(portkinds.GoProgram{Header: "HEADER", Module: moduleOfGo})
	if err != nil {
		t.Fatalf("rendering: %v", err)
	}

	for _, file := range files {
		for _, forbidden := range []string{"//", "/*", "@step", "beforeStep", "TODO", "unsafe"} {
			if strings.Contains(strings.ReplaceAll(file.Content, "//go:build ", ""), forbidden) {
				t.Errorf("%s holds %q", file.Origin, forbidden)
			}
		}
	}
}

func TestRemovingAnyKeyOfAnyKindFileOfACommandChangesTheGeneratedCodeOrIsRefused(t *testing.T) {
	t.Parallel()

	kindkeys.CheckThatEachKeyMatters(t, os.DirFS("../portkinds"), embeddedTable(t).Functions().Names(), outcomeOf)
}

func TestGeneratedCodeOfTheCommandKindsHoldsNoCommentAndNoStepOfATest(t *testing.T) {
	table := embeddedTable(t).WrittenIn(portkinds.Rust)

	ports, err := table.ResolveCommands(portkinds.Rust, cellOf(kindsOf(table)...))
	if err != nil {
		t.Fatalf("resolving every kind of a command: %v", err)
	}

	production, err := ports.RustFiles("HEADER", "crate::")
	if err != nil {
		t.Fatalf("rendering: %v", err)
	}

	tested, err := ports.WithSteps().RustFiles("HEADER", "crate::")
	if err != nil {
		t.Fatalf("rendering with steps: %v", err)
	}

	steps := 0

	for i, file := range production {
		kept := []string{}

		for _, line := range strings.Split(tested[i].Content, "\n") {
			if strings.HasPrefix(line, "crate::steps::before(") {
				steps++

				continue
			}

			kept = append(kept, line)
		}

		if strings.Join(kept, "\n") != file.Content {
			t.Errorf("%s/%s differs between the tests and a tool by more than its steps", file.Layer, file.Alias)
		}

		for _, forbidden := range []string{"//", "/*", "@step", "steps::", "TODO", "unsafe"} {
			if strings.Contains(strings.ReplaceAll(file.Content, `"://"`, ""), forbidden) {
				t.Errorf("%s/%s holds %q", file.Layer, file.Alias, forbidden)
			}
		}
	}

	if steps < 15 {
		t.Errorf("the tests stop at %d places, the runtime holds more", steps)
	}
}
