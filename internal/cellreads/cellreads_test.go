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

package cellreads_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cellreads"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cligo"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/reconcilergo"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorsrust"
)

const (
	greeter = "../vectorsrust/testdata/greeter"
	menu    = "../../demo/lsp-rust"
	social  = "../hexrust/testdata/social"
	paste   = "../hexrust/testdata/paste"
	website = "../../demo/website"
	desk    = "../../demo/desk"
	players = "../restgo/testdata/go"
)

type generator struct {
	program  string
	cell     string
	reads    func(srcDir string) ([]string, error)
	recorded []string
	prepare  func(t *testing.T, root string)
	generate func(t *testing.T, root string) (map[string]string, error)
}

func (g generator) copyOfTheProgram(t *testing.T) string {
	t.Helper()

	root := programtest.CopyFiles(t, g.program, filesOf(t, g.program, ".yaml", ".toml", ".proto", ".rs", ".mod", ".go")...)
	if g.prepare != nil {
		g.prepare(t, root)
	}

	return root
}

func goRootOf(program string, cells ...string) generator {
	return generator{
		program:  program,
		reads:    func(srcDir string) ([]string, error) { return cellreads.OfGoRoot(srcDir, cells) },
		recorded: []string{"wiring.yaml"},
		generate: goprogramtest.GenerateRoot,
	}
}

func buildThePlayers(t *testing.T, root string) {
	t.Helper()

	goprogramtest.DeclarePlayers(t, root)
	goprogramtest.Build(t, root)
}

func rootOfTheServers() generator {
	root := goRootOf(players, "adapter/notesclientadapter", "adapter/placesclientadapter", "driver/playersdriver", "driver/restdriver")
	root.prepare = buildThePlayers

	return root
}

func cellOf(program, name string, recorded ...string) generator {
	return generator{
		program: program, cell: "src/" + name, reads: cellreads.OfCell, recorded: recorded,
		generate: func(t *testing.T, root string) (map[string]string, error) {
			return programtest.GenerateCell(t, root, name)
		},
	}
}

func rootOf(program string, cells ...string) generator {
	return generator{
		program:  program,
		reads:    func(srcDir string) ([]string, error) { return cellreads.OfRoot(srcDir, cells) },
		recorded: []string{"api/menu.v1.yaml", "wiring.yaml"},
		generate: programtest.GenerateRoot,
	}
}

func generators() map[string]generator {
	return map[string]generator{
		"the commands":        cellOf(menu, "driver/cli", "cli.yaml"),
		"the language server": cellOf(menu, "driver/lsp", "lsp.yaml", "../../../api/menu.v1.yaml"),
		"the root":            rootOf(menu, "driver/cli", "driver/lsp"),
		"the cases": {
			program: menu, cell: "e2e", reads: cellreads.OfTests, recorded: []string{"cases.yaml"},
			generate: func(t *testing.T, root string) (map[string]string, error) {
				directory := filepath.Join(root, "e2e")
				cases := []byte(programtest.Read(t, menu, "e2e/cases.yaml"))
				file, err := vectorsrust.GenerateCases(cases, vectorsrust.Options{Service: "menu", SrcDir: directory})

				return map[string]string{file.Path: file.Content}, err
			},
		},
		"the vectors": {
			program: greeter, cell: "tests", reads: cellreads.OfTests, recorded: []string{"vectors.yaml"},
			generate: programtest.GenerateVectors,
		},
		"the reconcilers": {
			program: website, cell: reconcilergo.Place, reads: cellreads.OfReconcilers, recorded: []string{"../../../controllers.yaml"},
			generate: func(t *testing.T, root string) (map[string]string, error) {
				directory := filepath.Join(root, filepath.FromSlash(reconcilergo.Place))
				generated, err := reconcilergo.Generate([]byte(programtest.Read(t, website, "controllers.yaml")), reconcilergo.Options{Program: "website", SrcDir: directory})
				files := map[string]string{}

				for _, file := range generated {
					files[file.Path] = file.Content
				}

				return files, err
			},
		},
		"the commands of a Go program": {
			program: desk, cell: cligo.Place, reads: cellreads.OfGoCell, recorded: []string{"cli.yaml"}, generate: goprogramtest.GenerateCommands,
		},
		"a server of a Go program": {
			program: players, cell: "internal/driver/playersdriver", reads: cellreads.OfGoCell, recorded: []string{"../../../api/players.v1.yaml"},
			prepare: goprogramtest.DeclarePlayers,
			generate: func(t *testing.T, root string) (map[string]string, error) {
				return goprogramtest.GenerateServer(t, root, "internal/driver/playersdriver")
			},
		},
		"the root of a Go program":            goRootOf(desk, "driver/clidriver"),
		"the root of a Go program of servers": rootOfTheServers(),
		"the root of an operator":             goRootOf(website, "controller/reconcilercontroller"),
		"the root of a program with a client": rootOf(social, "driver/lines", "driver/tray", "adapter/identity_client"),
	}
}

func filesOf(t *testing.T, root string, extensions ...string) []string {
	t.Helper()

	files := []string{}
	err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		if entry != nil && entry.Name() == "target" {
			return filepath.SkipDir
		}

		if err != nil || !entry.Type().IsRegular() {
			return err
		}

		if slices.Contains(extensions, filepath.Ext(file)) {
			relative, err := filepath.Rel(root, file)
			files = append(files, relative)

			return err
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return files
}

func TestEveryFileThatChangesTheOutputOfAGeneratorIsInItsList(t *testing.T) {
	for name, g := range generators() {
		t.Run(name, func(t *testing.T) {
			root := g.copyOfTheProgram(t)
			directory := filepath.Join(root, g.cell)

			reads, err := g.reads(directory)
			if err != nil {
				t.Fatal(err)
			}

			before, err := g.generate(t, root)
			if err != nil {
				t.Fatal(err)
			}

			recorded := []string{filepath.Join(g.cell, "forge-dev.yaml")}
			for _, file := range slices.Concat(reads, g.recorded) {
				recorded = append(recorded, filepath.Join(g.cell, file))
			}

			for _, file := range filesOf(t, root, ".yaml", ".toml", ".proto", ".mod") {
				if slices.Contains(recorded, file) {
					continue
				}

				content := programtest.Read(t, root, file)
				programtest.Write(t, root, file, "broken: [")

				after, err := g.generate(t, root)
				if err != nil || fmt.Sprint(after) != fmt.Sprint(before) {
					t.Errorf("%s changes the output and is missing in the list %q: %v", file, reads, err)
				}

				programtest.Write(t, root, file, content)
			}
		})
	}
}

func TestAMissingFileIsReplacedByTheNearestDirectoryThatExists(t *testing.T) {
	const cell = "driver/tray"

	root := t.TempDir()
	programtest.Write(t, root, "Cargo.toml", "")
	programtest.Write(t, root, "controllers.yaml", programtest.Read(t, social, "controllers.yaml"))
	programtest.Write(t, root, "src/"+cell+"/mod.rs", "")

	reads, err := cellreads.OfRoot(root, []string{cell})
	if want := []string{"Cargo.toml", "controllers.yaml", "src", "src/" + cell}; err != nil || !slices.Equal(reads, want) {
		t.Errorf("got %q and %v, want %q", reads, err, want)
	}

	programtest.Write(t, root, "src/util/words.rs", "")

	reads, err = cellreads.OfRoot(root, []string{cell})
	if err != nil || !slices.Contains(reads, "src/util") {
		t.Errorf("a new file in src/util builds nothing, the list holds %q: %v", reads, err)
	}
}

func TestTheRootReadsEachDirectoryOfConcreteFunctions(t *testing.T) {
	root := programtest.CopyFiles(t, paste, filesOf(t, paste, ".yaml", ".toml", ".rs")...)
	programtest.Change(t, root, "controllers.yaml", "          - system\n", "          - system\n          - second\n")
	programtest.Write(t, root, "src/adapter/clipboard_second/open.rs", "")

	reads, err := cellreads.OfRoot(root, []string{"driver/cli"})
	if err != nil {
		t.Fatal(err)
	}

	for _, directory := range []string{"clipboard_system", "clipboard_second", "clipboard_version_windows", "directory_facts_linux", "notebook_memory"} {
		if !slices.Contains(reads, "src/adapter/"+directory) {
			t.Errorf("a changed function in %s builds nothing, the list holds %q", directory, reads)
		}
	}
}

func TestTheCasesReadTheDocumentThatOnlyTheProgramNames(t *testing.T) {
	root := programtest.CopyFiles(t, menu, filesOf(t, menu, ".yaml", ".toml")...)
	programtest.Change(t, root, "src/driver/lsp/forge-dev.yaml", "openapi:\n  specPath: ../../../api/menu.v1.yaml\n", "")

	reads, err := cellreads.OfTests(filepath.Join(root, "e2e"))
	if err != nil || !slices.Contains(reads, "../api/menu.v1.yaml") {
		t.Errorf("a changed schema builds no cases, the list holds %q: %v", reads, err)
	}
}

func TestTheListHoldsOnlyFilesThatExistRelativeToTheCell(t *testing.T) {
	for name, g := range generators() {
		t.Run(name, func(t *testing.T) {
			root := g.copyOfTheProgram(t)
			directory := filepath.Join(root, g.cell)

			reads, err := g.reads(directory)
			if err != nil {
				t.Fatal(err)
			}

			for _, file := range reads {
				if filepath.IsAbs(file) {
					t.Errorf("%s is absolute", file)
				}

				if _, err := os.Stat(filepath.Join(directory, file)); err != nil {
					t.Error(err)
				}
			}

			if !slices.ContainsFunc(slices.Concat(reads, g.recorded), func(file string) bool { return strings.HasSuffix(file, "controllers.yaml") }) {
				t.Errorf("controllers.yaml is missing in %q", reads)
			}
		})
	}
}
