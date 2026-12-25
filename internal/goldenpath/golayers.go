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

	goPackagesOfTheOutside = []string{
		"database/sql", "io/ioutil", "net", "net/http", "net/rpc", "net/smtp", "os", "os/exec", "os/signal", "os/user", "plugin", "syscall",
	}

	goPackagesThatNoDriverNeeds = []string{"database/sql", "io/ioutil", "os/exec", "plugin", "syscall"}

	goCallsOfTheOutside = map[string]string{
		"crypto/rand":    "declare a port for random values",
		"fmt.Print":      "return the text, and the driver prints it",
		"fmt.Printf":     "return the text, and the driver prints it",
		"fmt.Println":    "return the text, and the driver prints it",
		"log":            "return the text, and the driver prints it",
		"math/rand":      "declare a port for random values",
		"math/rand/v2":   "declare a port for random values",
		"time.After":     "declare a port for the clock",
		"time.AfterFunc": "declare a port for the clock",
		"time.NewTicker": "declare a port for the clock",
		"time.NewTimer":  "declare a port for the clock",
		"time.Now":       "declare a port for the clock",
		"time.Since":     "declare a port for the clock",
		"time.Sleep":     "declare a port for the clock",
		"time.Tick":      "declare a port for the clock",
		"time.Until":     "declare a port for the clock",
	}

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
			place, isOwn := strings.CutPrefix(imported, p.module+"/")
			if !isOwn {
				continue
			}

			other, name := goLayerOf(place)
			isTheSame := other == f.layer && name == f.name

			switch {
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

		report := func(imported, name string) {
			place, isOwn := strings.CutPrefix(imported, p.module+"/")
			if layer, _ := goLayerOf(place); isOwn && layer == built {
				findings = append(findings, Finding{
					Rule: "go-" + f.layer + "-builds-" + built, Path: f.path,
					Message: fmt.Sprintf("the file uses %s.%s, main builds each %s and hands it over as an interface", path.Base(place), name, built),
				})
			}
		}

		ast.Inspect(f.tree, func(node ast.Node) bool {
			switch held := node.(type) {
			case *ast.CallExpr:
				f.withSelector(held.Fun, report)
			case *ast.CompositeLit:
				f.withSelector(held.Type, report)
			case *ast.AssignStmt:
				for _, value := range held.Rhs {
					f.withSelector(value, report)
				}
			}

			return true
		})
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
			case decides && slices.Contains(goPackagesOfTheOutside, imported),
				f.layer == "driver" && slices.Contains(goPackagesThatNoDriverNeeds, imported):
				report(imported, "declare a port")
			}
		}

		for _, used := range f.selectors() {
			repair, isListed := goCallsOfTheOutside[used]

			switch owners := p.owners[used]; {
			case isALayer && len(owners) > 0:
				report(used, "declare a port of the kind "+strings.Join(owners, " or "))
			case decides && isListed:
				report(used, repair)
			}
		}
	}

	return findings
}

func (p goProgram) checkEnvironment() []Finding {
	findings := []Finding{}

	for _, f := range p.files {
		if f.isTest || f.isGenerated || f.layer == "" {
			continue
		}

		for _, used := range slices.Concat(f.importedPaths(), f.selectors()) {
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
			if imported == "C" || imported == "unsafe" {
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
