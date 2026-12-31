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
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const repository = "../.."

var accessesOfAFile = []string{
	"filepath.Glob", "filepath.Walk", "filepath.WalkDir", "fs.ReadDir", "os.DirFS",
	"os.Lstat", "os.Open", "os.OpenFile", "os.ReadDir", "os.ReadFile", "os.Stat",
}

var packagesOfTheGenerators = []string{
	"cmd/authz-gen", "cmd/chart-gen", "cmd/cli-go", "cmd/cli-rust-clap", "cmd/collector-gen", "cmd/grpc-rust-tonic", "cmd/hexagonal-go", "cmd/hexagonal-rust",
	"cmd/lsp-rust", "cmd/reconciler-go", "cmd/rest-go", "cmd/rest-rust", "cmd/tui-rust", "cmd/udp-rust", "cmd/vectors-rust",
	"internal/authzgen", "internal/chartgen", "internal/cligo", "internal/clippylist", "internal/clirust", "internal/collectorgen", "internal/commands", "internal/configgen",
	"internal/controllers", "internal/gomodule", "internal/grpcrust", "internal/hexgo", "internal/hexrust", "internal/labelkeys", "internal/lsprust",
	"internal/portkinds", "internal/program", "internal/reconcilergo", "internal/reconcilers", "internal/restapi", "internal/restgo", "internal/restrust", "internal/restspec", "internal/spectext", "internal/surface", "internal/tuirust",
	"internal/udprust", "internal/vectorcase", "internal/vectorsrust", "internal/wire", "pkg/cellmanifest",
}

var knownAccesses = map[string]int{
	"internal/authzgen/combine.go: loadModule: os.ReadFile":                  3,
	"internal/commands/declaration.go: ReadCell: os.ReadFile":                2,
	"internal/commands/declaration.go: RefuseUnusedFile: os.Stat":            1,
	"internal/commands/declaration.go: commandsOfDrivers: filepath.Glob":     1,
	"internal/commands/declaration.go: loaderOf: os.ReadFile":                1,
	"internal/controllers/controllers.go: RootOf: os.Stat":                   1,
	"internal/controllers/document_types.go: openAPI: os.ReadFile":           1,
	"internal/controllers/document_types.go: readDocumentTypes: os.ReadFile": 1,
	"internal/controllers/language.go: ReadBeside: os.ReadFile":              1,
	"internal/controllers/server_errors.go: kindsOfDrivers: filepath.Glob":   1,
	"internal/controllers/server_errors.go: kindsOfDrivers: os.ReadFile":     1,
	"internal/gomodule/gomodule.go: RootAbove: os.Stat":                      1,
	"internal/gomodule/gomodule.go: linesOf: os.ReadFile":                    1,
	"internal/hexgo/cells.go: checkNameOf: os.ReadFile":                      1,
	"internal/hexgo/concrete.go: fault: os.ReadFile":                         1,
	"internal/hexrust/cells.go: missing: os.Stat":                            1,
	"internal/hexrust/concrete_functions.go: faults: os.ReadFile":            1,
	"internal/hexrust/emit.go: modulesOf: os.ReadDir":                        1,
	"internal/portkinds/crates.go: cratesAbove: os.ReadFile":                 1,
	"internal/reconcilergo/cells.go: CheckProgram: os.ReadFile":              1,
	"internal/reconcilergo/cells.go: CheckProgram: os.Stat":                  1,
	"internal/reconcilergo/program.go: definitionFiles: filepath.Glob":       1,
	"internal/reconcilergo/program.go: definitionsOf: os.ReadFile":           1,
	"internal/vectorcase/tool.go: ToolOfAStage: os.Stat":                     1,
	"internal/vectorsrust/cases.go: checkCargoExample: os.ReadFile":          1,
	"internal/vectorsrust/cases.go: checkPathOfTheCases: os.ReadFile":        1,
	"internal/vectorsrust/program.go: readDriver: os.ReadFile":               1,
	"internal/vectorsrust/program.go: readOperations: os.ReadFile":           1,
	"internal/vectorsrust/program.go: readProgram: filepath.Glob":            1,
	"internal/vectorsrust/program.go: readRpcs: os.ReadFile":                 1,
	"pkg/cellmanifest/manifest.go: Read: os.ReadFile":                        1,
}

func accessesIn(t *testing.T, file string) map[string]int {
	t.Helper()

	tree, err := parser.ParseFile(token.NewFileSet(), filepath.Join(repository, file), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}

	found := map[string]int{}

	for _, declaration := range tree.Decls {
		name := "outside of a function"
		if function, ok := declaration.(*ast.FuncDecl); ok {
			name = function.Name.Name
		}

		ast.Inspect(declaration, func(node ast.Node) bool {
			selector, isSelector := node.(*ast.SelectorExpr)
			if !isSelector {
				return true
			}

			if owner, isName := selector.X.(*ast.Ident); isName {
				if access := owner.Name + "." + selector.Sel.Name; slices.Contains(accessesOfAFile, access) {
					found[file+": "+name+": "+access]++
				}
			}

			return true
		})
	}

	return found
}

func TestAGeneratorOpensNoFileThatTheListDoesNotKnow(t *testing.T) {
	found := map[string]int{}

	for _, name := range packagesOfTheGenerators {
		files, err := filepath.Glob(filepath.Join(repository, name, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s holds no Go file: %v", name, err)
		}

		for _, file := range files {
			if !strings.HasSuffix(file, "_test.go") {
				maps.Copy(found, accessesIn(t, name+"/"+filepath.Base(file)))
			}
		}
	}

	for access, times := range found {
		if times != knownAccesses[access] {
			t.Errorf("%s stands there %d times and %d are known. Add the file to the list in internal/cellreads, otherwise forge build keeps old code after a change of the file. Then change the number in knownAccesses", access, times, knownAccesses[access])
		}
	}

	for access := range knownAccesses {
		if found[access] == 0 {
			t.Errorf("%s is gone, remove the entry from knownAccesses", access)
		}
	}
}
