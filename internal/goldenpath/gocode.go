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

package goldenpath

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/generatedfile"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
)

type goFile struct {
	path        string
	layer       string
	name        string
	isTest      bool
	isGenerated bool
	tree        *ast.File
}

type goProgram struct {
	root   string
	module string
	files  []goFile
	owners map[string][]string
}

func goLayerOf(directory string) (string, string) {
	parts := strings.Split(directory, "/")
	if len(parts) < 2 || parts[0] != "internal" {
		return "", ""
	}

	if _, isALayer := goLayers[parts[1]]; !isALayer && parts[1] != "mocks" {
		return "", ""
	}

	return parts[1], strings.Join(parts[2:], "/")
}

func readGoProgram(rootDir string) (goProgram, error) {
	module, err := gomodule.Name(rootDir)
	if err != nil {
		return goProgram{}, err
	}

	table, err := portkinds.Embedded()
	if err != nil {
		return goProgram{}, fmt.Errorf("loading the port kinds: %w", err)
	}

	p := goProgram{root: rootDir, module: module, owners: table.Owners(portkinds.Go)}

	for _, directory := range []string{"cmd", "internal"} {
		if !dirExists(filepath.Join(rootDir, directory)) {
			continue
		}

		if err := filepath.WalkDir(filepath.Join(rootDir, directory), p.take); err != nil {
			return goProgram{}, fmt.Errorf("reading the Go files: %w", err)
		}
	}

	return p, nil
}

func (p *goProgram) take(file string, entry fs.DirEntry, err error) error {
	if err != nil {
		return err
	}

	if entry.IsDir() {
		if isOutsideOfTheGoProgram(file, entry.Name()) {
			return filepath.SkipDir
		}

		return nil
	}

	if !strings.HasSuffix(file, ".go") {
		return nil
	}

	relative, err := filepath.Rel(p.root, file)
	if err != nil {
		return fmt.Errorf("naming %q: %w", file, err)
	}

	source, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("reading %q: %w", relative, err)
	}

	tree, err := parser.ParseFile(token.NewFileSet(), relative, source, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return fmt.Errorf("reading the Go code: %w", err)
	}

	relative = filepath.ToSlash(relative)
	layer, name := goLayerOf(path.Dir(relative))

	p.files = append(p.files, goFile{
		path: relative, layer: layer, name: name, tree: tree,
		isTest: strings.HasSuffix(relative, "_test.go"), isGenerated: generatedfile.Is(relative, string(source)),
	})

	return nil
}

func (p goProgram) isGeneratedDirectory(directory string) bool {
	found := false

	for _, f := range p.files {
		if path.Dir(f.path) == directory && !f.isTest {
			if !f.isGenerated {
				return false
			}

			found = true
		}
	}

	return found
}

func (f goFile) importedPaths() []string {
	paths := []string{}

	for _, imported := range f.tree.Imports {
		if value, err := strconv.Unquote(imported.Path.Value); err == nil {
			paths = append(paths, value)
		}
	}

	return paths
}

func (f goFile) withSelector(expression ast.Expr, use func(imported, name string)) {
	selector, isSelector := expression.(*ast.SelectorExpr)
	if !isSelector {
		return
	}

	owner, isName := selector.X.(*ast.Ident)
	if !isName {
		return
	}

	for i, imported := range f.importedPaths() {
		name := path.Base(imported)
		if given := f.tree.Imports[i].Name; given != nil {
			name = given.Name
		}

		if name == owner.Name {
			use(imported, selector.Sel.Name)
		}
	}
}

func (f goFile) selectors() []string {
	names := []string{}

	ast.Inspect(f.tree, func(node ast.Node) bool {
		if selector, isSelector := node.(*ast.SelectorExpr); isSelector {
			f.withSelector(selector, func(imported, name string) {
				if full := imported + "." + name; !slices.Contains(names, full) {
					names = append(names, full)
				}
			})
		}

		return true
	})

	return names
}

func (f goFile) exportedNames() []string {
	names := []string{}

	take := func(name *ast.Ident) {
		if name.IsExported() {
			names = append(names, name.Name)
		}
	}

	for _, declaration := range f.tree.Decls {
		switch held := declaration.(type) {
		case *ast.FuncDecl:
			take(held.Name)
		case *ast.GenDecl:
			for _, spec := range held.Specs {
				switch declared := spec.(type) {
				case *ast.TypeSpec:
					take(declared.Name)
				case *ast.ValueSpec:
					for _, name := range declared.Names {
						take(name)
					}
				}
			}
		}
	}

	return names
}
