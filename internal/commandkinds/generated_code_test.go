package commandkinds_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"strings"
	"testing"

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

	ports, err := table.ResolveCommands(portkinds.Rust, cellOf(kind))
	if err != nil {
		return kindkeys.Refused + err.Error()
	}

	rendered, err := modulesOf(ports, "sample")
	if err != nil {
		return kindkeys.Refused + err.Error()
	}

	outcome, err := json.Marshal([]interface{}{rendered, ports.Crates(), ports.Command("sample"), functionCases(kind), table.Owners(portkinds.Rust)})
	if err != nil {
		t.Fatalf("writing the outcome of %s: %v", name, err)
	}

	return string(outcome)
}

func TestRemovingAnyKeyOfAnyKindFileOfACommandChangesTheGeneratedCodeOrIsRefused(t *testing.T) {
	kindkeys.CheckThatEachKeyMatters(t, os.DirFS("../portkinds"), embeddedTable(t).Functions().Names(), func(files fs.FS, name string) string {
		return outcomeOf(t, files, name)
	})
}

func TestGeneratedCodeOfTheCommandKindsHoldsNoCommentAndNoStepOfATest(t *testing.T) {
	table := embeddedTable(t)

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
