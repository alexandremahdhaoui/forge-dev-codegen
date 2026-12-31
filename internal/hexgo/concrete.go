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

package hexgo

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	reservedPort      = "Run"
	programVersion    = "ProgramVersion"
	versionOfTheBuild = "version"
)

var errReservedPort = errors.New("the name is reserved, the generated adapter that performs a list of changes stands in internal/adapter/runadapter")

type concreteView struct {
	Header     string
	Package    string
	Port       string
	Types      string
	ReadsTypes bool
	Methods    []concreteMethod
	Adapters   []concreteAdapter
	Adapter    concreteAdapter
}

type concreteMethod struct {
	Name     string
	Declared string
	Takes    []argument
	Answer   string
}

type argument struct {
	Name string
	Type string
}

type concreteAdapter struct {
	Name     string
	Exported string
	Target   string
	Config   []typeField
}

type builtAdapter struct {
	Package string
	New     string
	Config  map[string]cellmanifest.ConfigField
	Fields  map[string]string
	Needs   []string

	Constants []assignment
}

func (m concreteMethod) Signature() string {
	arguments := []string{"ctx context.Context"}
	for _, a := range m.Takes {
		arguments = append(arguments, a.Name+" "+a.Type)
	}

	return m.Name + "(" + strings.Join(arguments, ", ") + ") " + m.Answers()
}

func (m concreteMethod) Answers() string {
	if m.Answer == "" {
		return "error"
	}

	return "(" + m.Answer + ", error)"
}

func (m concreteMethod) Call(adapter string) string {
	arguments := []string{"ctx", "port.adapter"}
	for _, a := range m.Takes {
		arguments = append(arguments, a.Name)
	}

	return adapter + m.Name + "(" + strings.Join(arguments, ", ") + ")"
}

func (w *writer) goType(shape controllers.Shape) string { return shape.Go(w.typesPackage() + ".") }

func adapterPackage(port string) string { return goname.Word(port) + "adapter" }

func adapterPlace(port string) string { return "internal/adapter/" + adapterPackage(port) }

func openFile(adapter string) string { return adapter + "_open.go" }

func FilesOfConcreteFunctions(spec *controllers.Spec) []string {
	files := []string{}

	for _, port := range spec.ConcretePorts {
		for _, adapter := range port.Adapters {
			names := []string{adapter.Name + ".go", openFile(adapter.Name)}
			for _, method := range port.Methods {
				names = append(names, goname.File(adapter.Name, method.Name))
			}

			for _, name := range names {
				files = append(files, path.Join(adapterPlace(port.Name), name))
			}
		}
	}

	return files
}

func (w *writer) addConcretePorts() error {
	for _, declared := range w.spec.ConcretePorts {
		if err := w.addConcretePort(declared); err != nil {
			return fmt.Errorf("%s port %q: %w", controllers.ConcreteKind, declared.Name, err)
		}
	}

	return nil
}

func (w *writer) methodOf(declared controllers.ConcreteMethod) concreteMethod {
	method := concreteMethod{Name: goname.Exported(declared.Name), Declared: declared.Name}
	if declared.Answers != nil {
		method.Answer = w.goType(*declared.Answers)
	}

	for _, a := range declared.Takes {
		method.Takes = append(method.Takes, argument{Name: goname.Argument(a.Name), Type: w.goType(a.Shape)})
	}

	return method
}

func (w *writer) addConcretePort(declared controllers.ConcretePort) error {
	if declared.Name == reservedPort {
		return errReservedPort
	}

	view := concreteView{
		Header: header, Package: adapterPackage(declared.Name), Port: declared.Name, Types: w.packageOf(w.typesPlace()),
	}

	for _, m := range declared.Methods {
		if goname.HasMeaningInAFileName(m.Name) {
			return fmt.Errorf("method %q: Go reads the last word of the file name as a system or as a test, choose another name", m.Name)
		}

		method := w.methodOf(m)
		view.ReadsTypes = view.ReadsTypes || strings.Contains(method.Signature(), w.typesPackage()+".")
		view.Methods = append(view.Methods, method)
	}

	for _, a := range declared.Adapters {
		isAnImport := slices.Contains([]string{"context", "fmt", w.typesPackage()}, a.Name)
		if goname.BelongsToGo(a.Name) || isAnImport || goname.HasMeaningInAFileName(a.Name) {
			return fmt.Errorf("adapter %q: the struct of the adapter gets this name, and the name has a meaning in Go or names an imported package, choose another name", a.Name)
		}

		declaredAdapter := viewOfAdapter(a)
		if err := refuseAFieldThatHidesFormat(declaredAdapter.Config); err != nil {
			return fmt.Errorf("adapter %q: config: %w", a.Name, err)
		}

		adapter, err := withProgramVersion(declaredAdapter)
		if err != nil {
			return err
		}

		view.Adapters = append(view.Adapters, adapter)
	}

	place := adapterPlace(declared.Name)
	if err := w.render(path.Join(place, filePrefix+"port.go"), "port.go.tmpl", view); err != nil {
		return err
	}

	w.ports = append(w.ports, cellmanifest.Port{Trait: declared.Name, Module: "port"})
	w.injectIntoConcrete(view)

	for i, a := range declared.Adapters {
		view.Adapter = view.Adapters[i]

		faults, err := w.faultsOf(place, view)
		if err != nil {
			return err
		}

		for _, fault := range faults {
			w.missing = append(w.missing, fmt.Sprintf("%s port %q: %s", controllers.ConcreteKind, declared.Name, fault))
		}

		if err := w.render(path.Join(place, filePrefix+a.Name+".go"), "adapter.go.tmpl", view); err != nil {
			return err
		}

		if a.Target != "" {
			if err := w.render(path.Join(place, filePrefix+"without_"+a.Name+".go"), "other_target.go.tmpl", view); err != nil {
				return err
			}
		}

		w.provideAdapter(declared.Name, a, view)
		w.passProgramVersion(declared.Name, a.Name)
	}

	return nil
}

func withProgramVersion(adapter concreteAdapter) (concreteAdapter, error) {
	if slices.ContainsFunc(adapter.Config, func(f typeField) bool { return f.Name == programVersion }) {
		return concreteAdapter{}, fmt.Errorf("adapter %q: config: a field gets the Go name %s, and the generator adds this field with the version of the program, choose another name", adapter.Name, programVersion)
	}

	adapter.Config = append(adapter.Config, typeField{Name: programVersion, Type: "string"})

	return adapter, nil
}

func (w *writer) passProgramVersion(port, adapter string) {
	name := rustname.AdapterName(port, adapter)
	built := w.built[name]
	built.Constants = []assignment{{Name: programVersion, Value: versionOfTheBuild}}
	w.built[name] = built
}

func viewOfAdapter(declared controllers.ConcreteAdapter) concreteAdapter {
	view := concreteAdapter{Name: declared.Name, Exported: goname.Exported(declared.Name), Target: declared.Target}

	for _, name := range slices.Sorted(maps.Keys(declared.Config)) {
		field := declared.Config[name]
		kind := map[string]string{cellmanifest.FieldTypeInteger: "int64", cellmanifest.FieldTypeBoolean: "bool", cellmanifest.FieldTypeDuration: "time.Duration"}[field.Type]

		if kind == "" {
			kind = "string"
		}

		view.Config = append(view.Config, typeField{Name: goname.Exported(name), Type: kind, Secret: field.Secret})
	}

	if view.Target == "macos" {
		view.Target = "darwin"
	}

	return view
}

func (a concreteAdapter) HoldsSecret() bool {
	return slices.ContainsFunc(a.Config, func(f typeField) bool { return f.Secret })
}

func (v concreteView) HoldsSecret() bool {
	return slices.ContainsFunc(v.Adapters, concreteAdapter.HoldsSecret)
}

func (w *writer) provideAdapter(port string, declared controllers.ConcreteAdapter, view concreteView, operations ...cellmanifest.Operation) {
	config, fields := map[string]cellmanifest.ConfigField{}, map[string]string{}

	for name, field := range declared.Config {
		config[rustname.Snake(name)] = field
		fields[rustname.Snake(name)] = goname.Exported(name)
	}

	name := rustname.AdapterName(port, declared.Name)
	w.adapters = append(w.adapters, cellmanifest.Adapter{
		Name: name, Type: view.Adapter.Exported, Module: "adapter", Implements: port, Config: config, Fallible: true, Operations: operations,
	})
	w.built[name] = builtAdapter{Package: view.Package, New: view.Adapter.Exported, Config: config, Fields: fields}
}

type writtenPart struct {
	file string
	name string
	want string
}

func (w *writer) faultsOf(place string, view concreteView) ([]string, error) {
	a := view.Adapter
	parts := []writtenPart{
		{file: a.Name + ".go", name: a.Name},
		{file: openFile(a.Name), name: "open" + a.Exported, want: "func(ctx context.Context, config " + a.Exported + "Config) (*" + a.Name + ", error)"},
	}

	for _, m := range view.Methods {
		takes := []string{"ctx context.Context", "adapter *" + a.Name}
		for _, taken := range m.Takes {
			takes = append(takes, taken.Name+" "+taken.Type)
		}

		parts = append(parts, writtenPart{
			file: goname.File(a.Name, m.Declared), name: a.Name + m.Name, want: "func(" + strings.Join(takes, ", ") + ") " + m.Answers(),
		})
	}

	faults := []string{}

	for _, part := range parts {
		fault, err := part.fault(w.srcDir, path.Join(place, part.file), a.Target)
		if err != nil {
			return nil, err
		}

		if fault != "" {
			faults = append(faults, fault)
		}
	}

	return faults, nil
}

func (p writtenPart) signature() string {
	if p.want == "" {
		return "type " + p.name + " struct"
	}

	return "func " + p.name + strings.TrimPrefix(p.want, "func")
}

func (p writtenPart) fault(srcDir, file, target string) (string, error) {
	source, err := os.ReadFile(filepath.Join(srcDir, filepath.FromSlash(file)))
	if errors.Is(err, fs.ErrNotExist) {
		return file + " is missing, create the file with " + p.signature(), nil
	}

	if err != nil {
		return "", fmt.Errorf("reading %s: %w", file, err)
	}

	tree, err := parser.ParseFile(token.NewFileSet(), file, source, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return fmt.Sprintf("%s is no Go code: %v", file, err), nil
	}

	if target != "" && !isBuiltFor(tree, target) {
		return fmt.Sprintf("%s needs the first line //go:build %s, because the adapter has the target %s", file, target, target), nil
	}

	if !p.isIn(tree) {
		return file + " does not hold the expected code, write " + p.signature(), nil
	}

	return "", nil
}

func isBuiltFor(tree *ast.File, target string) bool {
	for _, group := range tree.Comments {
		for _, line := range group.List {
			if wanted, err := constraint.Parse(line.Text); err == nil && group.Pos() < tree.Package {
				return wanted.String() == target
			}
		}
	}

	return false
}

func (p writtenPart) isIn(tree *ast.File) bool {
	for _, declaration := range tree.Decls {
		switch declared := declaration.(type) {
		case *ast.FuncDecl:
			if declared.Name.Name == p.name && declared.Recv == nil && p.want != "" {
				return typesOf(declared.Type) == typesOfText(p.want)
			}
		case *ast.GenDecl:
			for _, spec := range declared.Specs {
				if t, isType := spec.(*ast.TypeSpec); isType && t.Name.Name == p.name && p.want == "" {
					_, isStruct := t.Type.(*ast.StructType)

					return isStruct
				}
			}
		}
	}

	return false
}

func typesOfText(signature string) string {
	parsed, err := parser.ParseExpr(signature)
	if err != nil {
		return signature
	}

	function, _ := parsed.(*ast.FuncType)

	return typesOf(function)
}

var qualifier = regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_]*\.`)

func typesOf(function *ast.FuncType) string {
	if function == nil {
		return ""
	}

	parts := []string{}

	for _, list := range []*ast.FieldList{function.Params, function.Results} {
		if list == nil {
			continue
		}

		for _, field := range list.List {
			var text bytes.Buffer

			_ = printer.Fprint(&text, token.NewFileSet(), field.Type)

			for range max(len(field.Names), 1) {
				parts = append(parts, qualifier.ReplaceAllString(text.String(), ""))
			}
		}

		parts = append(parts, "->")
	}

	return strings.Join(parts, " ")
}
