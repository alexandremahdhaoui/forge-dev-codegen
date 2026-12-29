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

package yaml12_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var (
	readers = []string{"NewDecoder", "Unmarshal", "UnmarshalStrict", "YAMLToJSON", "YAMLToJSONStrict"}

	filesWithTheirOwnReader = []string{
		"internal/configgen/spec.go",
		"internal/yaml12/yaml12.go",
		"internal/yamltest/yamltest.go",
	}
)

func TestOnlyThisPackageReadsAValueWithALibraryOfYAML(t *testing.T) {
	const root = "../.."

	found := []string{}

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		isWithoutSources := filepath.Dir(path) == root && slices.Contains([]string{".forge", ".git", "build", "demo", "tmp"}, entry.Name())

		if entry.IsDir() && (entry.Name() == "testdata" || isWithoutSources) {
			return filepath.SkipDir
		}

		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}

		if callsAReader(file) {
			place, err := filepath.Rel(root, path)
			found = append(found, filepath.ToSlash(place))

			return err
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(found, filesWithTheirOwnReader) {
		t.Errorf("these files read YAML with a library: %v, want only %v, call yaml12 in place of the library", found, filesWithTheirOwnReader)
	}
}

func callsAReader(file *ast.File) bool {
	names := []string{}

	for _, imported := range file.Imports {
		if strings.Contains(imported.Path.Value, "yaml") {
			name := "yaml"
			if imported.Name != nil {
				name = imported.Name.Name
			}

			names = append(names, name)
		}
	}

	calls := false

	ast.Inspect(file, func(node ast.Node) bool {
		if selected, isSelector := node.(*ast.SelectorExpr); isSelector {
			library, isName := selected.X.(*ast.Ident)
			calls = calls || isName && slices.Contains(names, library.Name) && slices.Contains(readers, selected.Sel.Name)
		}

		return true
	})

	return calls
}
