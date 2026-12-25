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
	"path"
	"slices"
	"strconv"
	"strings"
)

type goLayer struct {
	suffix  string
	imports []string
}

var goLayers = map[string]goLayer{
	"adapter":    {suffix: "adapter", imports: []string{"types", "util"}},
	"controller": {suffix: "controller", imports: []string{"adapter", "controller", "types", "util"}},
	"driver":     {suffix: "driver", imports: []string{"controller", "types", "util"}},
	"types":      {suffix: "types", imports: []string{"types", "util"}},
	"util":       {imports: []string{"util"}},
}

var (
	goDecidingLayers = []string{"controller", "types", "util"}

	goPackagesThatOnlyCompute = []string{
		"archive/tar", "bufio", "bytes", "cmp", "compress", "container", "context", "crypto", "embed", "encoding", "errors", "fmt", "go/token",
		"hash", "html", "image", "index", "io", "iter", "maps", "math", "net/netip", "net/url", "path", "reflect", "regexp", "slices", "sort",
		"strconv", "strings", "structs", "sync", "text", "time", "unicode", "unique",
	}

	goPackagesThatNoDriverNeeds = []string{"database/sql", "io/ioutil", "os/exec", "plugin", "syscall"}

	goCallsOfTheOutside = map[string]string{
		"crypto/rand":                "declare a port for random values",
		"crypto/tls":                 "declare a port",
		"crypto/x509.SystemCertPool": "declare a port that reads files",
		"fmt.Print":                  "return the text, and the driver prints it",
		"fmt.Printf":                 "return the text, and the driver prints it",
		"fmt.Println":                "return the text, and the driver prints it",
		"html/template.ParseFiles":   "declare a port that reads files",
		"html/template.ParseGlob":    "declare a port that reads files",
		"io/ioutil":                  "declare a port",
		"log":                        "return the text, and the driver prints it",
		"log/slog":                   "return the text, and the driver prints it",
		"math/rand":                  "declare a port for random values",
		"math/rand/v2":               "declare a port for random values",
		"path/filepath.Abs":          "declare a port that reads files",
		"path/filepath.EvalSymlinks": "declare a port that reads files",
		"path/filepath.Glob":         "declare a port that reads files",
		"path/filepath.Walk":         "declare a port that reads files",
		"path/filepath.WalkDir":      "declare a port that reads files",
		"text/template.ParseFiles":   "declare a port that reads files",
		"text/template.ParseGlob":    "declare a port that reads files",
		"time.After":                 "declare a port for the clock",
		"time.AfterFunc":             "declare a port for the clock",
		"time.LoadLocation":          "declare a port that reads files",
		"time.NewTicker":             "declare a port for the clock",
		"time.NewTimer":              "declare a port for the clock",
		"time.Now":                   "declare a port for the clock",
		"time.Since":                 "declare a port for the clock",
		"time.Sleep":                 "declare a port for the clock",
		"time.Tick":                  "declare a port for the clock",
		"time.Until":                 "declare a port for the clock",
	}

	goPackagesOfTemplates = []string{"html/template", "text/template"}

	goPackagesThatHideCalls = []string{"C", "unsafe"}

	goReadsOfTheEnvironment = []string{
		"flag", "os.Args", "os.Environ", "os.ExpandEnv", "os.Getenv", "os.LookupEnv", "os.Setenv", "os.Unsetenv",
	}
)

func (p goProgram) checkDirections() []Finding {
	findings := []Finding{}

	for _, f := range p.files {
		layer, isALayer := goLayers[f.layer]
		if !isALayer || f.isTest {
			continue
		}

		for _, imported := range f.importedPaths() {
			place, isOwn := p.ownPlace(imported)
			if !isOwn {
				continue
			}

			other, name := goLayerOf(place)
			isTheSame := other == f.layer && name == f.name

			switch {
			case p.isLeftOut(place):
				findings = append(findings, Finding{
					Rule: "go-import-outside-layout", Path: f.path,
					Message: fmt.Sprintf("the file imports %s, and the go command and this linter leave such a directory out, move that package to its layer", place),
				})
			case isTheSame || slices.Contains(layer.imports, other):
			case other != "":
				findings = append(findings, Finding{
					Rule: "go-" + f.layer + "-imports-" + other, Path: f.path,
					Message: fmt.Sprintf("the layer %s imports %s, and it may import only %s", f.layer, place, inWords(layer.imports)),
				})
			case !p.isGeneratedDirectory(place):
				findings = append(findings, Finding{
					Rule: "go-import-outside-layout", Path: f.path,
					Message: fmt.Sprintf("the file imports %s, which stands outside of the layers, move that package to its layer", place),
				})
			}
		}
	}

	return findings
}

func (p goProgram) checkConstructors() []Finding {
	findings := []Finding{}
	builtByMain := map[string]string{"controller": "adapter", "driver": "controller"}

	for _, f := range p.files {
		built, needsMain := builtByMain[f.layer]
		if !needsMain || f.isTest || f.isGenerated {
			continue
		}

		for _, used := range f.selectors() {
			place, isOwn := p.ownPlace(used.imported)
			if layer, _ := goLayerOf(place); isOwn && layer == built && p.isFunction(place, used.name) {
				findings = append(findings, Finding{
					Rule: "go-" + f.layer + "-builds-" + built, Path: f.path,
					Message: fmt.Sprintf("the file uses %s.%s, main builds each %s and hands it over as an interface", path.Base(place), used.name, built),
				})
			}
		}
	}

	return findings
}

func (p goProgram) checkOutside() []Finding {
	findings := []Finding{}

	for _, f := range p.files {
		if f.isTest || f.isGenerated || f.layer == "adapter" {
			continue
		}

		_, isALayer := goLayers[f.layer]
		decides := slices.Contains(goDecidingLayers, f.layer)

		report := func(name, repair string) {
			findings = append(findings, Finding{
				Rule: "go-outside-of-adapter", Path: f.path,
				Message: fmt.Sprintf("the file uses %s, and only an adapter reaches the outside world, %s", name, repair),
			})
		}

		for _, imported := range f.importedPaths() {
			repair, isListed := goCallsOfTheOutside[imported]

			switch {
			case decides && isListed:
				report(imported, repair)
			case decides && p.reachesOutside(imported),
				f.layer == "driver" && slices.Contains(goPackagesThatNoDriverNeeds, imported):
				report(imported, "declare a port")
			}
		}

		for _, used := range f.selectors() {
			repair, isListed := goCallsOfTheOutside[used.String()]

			switch owners := p.owners[used.String()]; {
			case isALayer && len(owners) > 0:
				report(used.String(), "declare a port of the kind "+strings.Join(owners, " or "))
			case decides && isListed:
				report(used.String(), repair)
			}
		}

		if !decides {
			continue
		}

		for _, used := range p.hiddenCalls(f) {
			report(used, "declare a port, or return the text, and the driver prints it")
		}
	}

	return findings
}

func (p goProgram) reachesOutside(imported string) bool {
	if _, isOwn := p.ownPlace(imported); isOwn || slices.Contains(goReadsOfTheEnvironment, imported) || slices.Contains(goPackagesThatHideCalls, imported) {
		return false
	}

	family, _, _ := strings.Cut(imported, "/")
	if isOfTheStandardLibrary := !strings.Contains(family, "."); isOfTheStandardLibrary {
		return !slices.Contains(goPackagesThatOnlyCompute, imported) && !slices.Contains(goPackagesThatOnlyCompute, family)
	}

	return slices.ContainsFunc(p.systemLibraries, func(library string) bool {
		return imported == library || strings.HasPrefix(imported, library+"/")
	})
}

func (p goProgram) hiddenCalls(f goFile) []string {
	calls := []string{}
	usesTemplates := slices.ContainsFunc(f.importedPaths(), func(imported string) bool { return slices.Contains(goPackagesOfTemplates, imported) })

	ast.Inspect(f.tree, func(node ast.Node) bool {
		switch held := node.(type) {
		case *ast.CallExpr:
			called, isName := held.Fun.(*ast.Ident)
			if isName && (called.Name == "print" || called.Name == "println") && called.Obj == nil && !p.isFunction(path.Dir(f.path), called.Name) {
				calls = append(calls, called.Name)
			}
		case *ast.SelectorExpr:
			_, isOfAPackage := f.selectorOf(held)
			if usesTemplates && !isOfAPackage && (held.Sel.Name == "ParseFiles" || held.Sel.Name == "ParseGlob") {
				calls = append(calls, held.Sel.Name)
			}
		}

		return true
	})

	return calls
}

func (p goProgram) checkEnvironment() []Finding {
	findings := []Finding{}

	for _, f := range p.files {
		if f.isTest || f.isGenerated || f.layer == "" {
			continue
		}

		uses := f.importedPaths()
		for _, used := range f.selectors() {
			uses = append(uses, used.String())
		}

		for _, used := range uses {
			if slices.Contains(goReadsOfTheEnvironment, used) {
				findings = append(findings, Finding{
					Rule: "go-environment", Path: f.path,
					Message: fmt.Sprintf("the file uses %s, declare a setting in controllers.yaml, and the generated config reads it", used),
				})
			}
		}
	}

	return findings
}

func (p goProgram) checkHiddenUses() []Finding {
	findings := []Finding{}

	for _, f := range p.files {
		if f.isTest || f.isGenerated || f.layer == "" {
			continue
		}

		report := func(use, reason string) {
			findings = append(findings, Finding{Rule: "go-hidden-use", Path: f.path, Message: fmt.Sprintf("the file holds %s, and %s", use, reason)})
		}

		for _, imported := range f.tree.Imports {
			if imported.Name != nil && imported.Name.Name == "." {
				report("the import . "+imported.Path.Value, "such an import hides which package a name comes from")
			}
		}

		for _, imported := range f.importedPaths() {
			if slices.Contains(goPackagesThatHideCalls, imported) {
				report("the import "+strconv.Quote(imported), "such code hides its calls from this check")
			}
		}

		for _, group := range f.tree.Comments {
			for _, comment := range group.List {
				if strings.HasPrefix(comment.Text, "//go:linkname") {
					report("the line "+comment.Text, "such a line hides a call from this check")
				}
			}
		}
	}

	return findings
}

func (p goProgram) checkTypes() []Finding {
	findings := []Finding{}

	for _, f := range p.files {
		if f.layer != "types" || f.isTest || f.isGenerated {
			continue
		}

		ast.Inspect(f.tree, func(node ast.Node) bool {
			if declared, isType := node.(*ast.TypeSpec); isType {
				if _, isInterface := declared.Type.(*ast.InterfaceType); isInterface {
					findings = append(findings, Finding{
						Rule: "go-interface-in-types", Path: f.path,
						Message: fmt.Sprintf("%s is an interface, declare it in the package that implements it", declared.Name.Name),
					})
				}
			}

			return true
		})
	}

	return findings
}

func (p goProgram) checkWrittenAdapters() []Finding {
	findings := []Finding{}
	generated := map[string]bool{}

	for _, f := range p.files {
		if f.layer == "adapter" && f.isGenerated {
			generated[f.name] = true
		}
	}

	for _, f := range p.files {
		if f.isTest || f.isGenerated {
			continue
		}

		switch {
		case f.layer == "adapter" && !generated[f.name]:
			findings = append(findings, Finding{
				Rule: "go-hand-written-adapter", Path: f.path,
				Message: "no generator wrote this adapter, declare a port in controllers.yaml, and the kind runConcreteFunctions leaves one file per function to you",
			})
		case f.layer == "adapter":
			for _, name := range f.exportedNames() {
				findings = append(findings, Finding{
					Rule: "go-concrete-function", Path: f.path,
					Message: fmt.Sprintf("%s starts with an upper case letter, other packages reach the adapter only through its port, write a lower case letter", name),
				})
			}
		case strings.HasPrefix(f.path, "cmd/"):
			findings = append(findings, Finding{
				Rule: "go-hand-written-main", Path: f.path, Message: "hexagonal-go writes every file of main from wiring.yaml, move the code to its layer",
			})
		}
	}

	return findings
}
