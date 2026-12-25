// Copyright 2024 Alexandre Mahdhaoui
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

package hexrust

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rusttext"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const failurePort = "failure"

func rustOfType(name string) string {
	return "crate::types::" + rustname.Snake(name) + "::" + name
}

func (w *writer) takenAs(shape controllers.Shape) string {
	switch owned := shape.Rust(rustOfType); {
	case w.spec.IsCopy(shape) || shape.Kind == controllers.Optional:
		return owned
	case shape.Kind == controllers.String:
		return "&str"
	case shape.Kind == controllers.Bytes:
		return "&[u8]"
	case shape.Kind == controllers.List:
		return "&[" + shape.Item.Rust(rustOfType) + "]"
	default:
		return "&" + owned
	}
}

type concretePort struct {
	Header  string
	Trait   string
	Snake   string
	Methods []concreteMethod
}

type concreteMethod struct {
	Name    string
	Const   string
	Takes   []fieldPlan
	Answers string
}

type concreteAdapter struct {
	concretePort

	Directory string
	Struct    string
	Target    string
	Config    []fieldPlan
	Modules   []string
}

type mountedDirectory struct {
	Name   string
	Target string
}

func (w *writer) portOfConcrete(declared controllers.ConcretePort) concretePort {
	port := concretePort{Header: header, Trait: declared.Name, Snake: rustname.Snake(declared.Name)}

	for _, m := range declared.Methods {
		method := concreteMethod{Name: rustname.Snake(m.Name), Const: rustname.Upper(m.Name), Answers: "()"}
		if m.Answers != nil {
			method.Answers = m.Answers.Rust(rustOfType)
		}

		for _, argument := range m.Takes {
			method.Takes = append(method.Takes, fieldPlan{Name: rustname.RustIdent(argument.Name), Expr: w.takenAs(argument.Shape)})
		}

		port.Methods = append(port.Methods, method)
	}

	return port
}

func (w *writer) addConcreteFunctions() error {
	var missing []string

	for _, declared := range w.spec.ConcretePorts {
		user := fmt.Sprintf("%s port %q", controllers.ConcreteKind, declared.Name)
		if err := portkinds.CheckCratesOf(w.srcDir, user, []string{"thiserror"}); err != nil {
			return err
		}

		port := w.portOfConcrete(declared)
		if err := w.render(concreteTemplates, rustlayers.Port, port.Snake, "port", port); err != nil {
			return err
		}

		if err := w.provide(cellmanifest.Port{Trait: port.Trait, Module: rustlayers.Port + "::" + port.Snake}); err != nil {
			return err
		}

		w.injectInto(port.injected())

		for _, adapter := range declared.Adapters {
			faults, err := w.addConcreteAdapter(port, adapter)
			if err != nil {
				return fmt.Errorf("%s: adapter %q: %w", user, adapter.Name, err)
			}

			for _, fault := range faults {
				missing = append(missing, user+": "+fault)
			}
		}
	}

	if len(missing) > 0 {
		return errors.New(strings.Join(missing, "\n"))
	}

	if len(w.spec.ConcretePorts) == 0 {
		return nil
	}

	return w.addRuntime("", rustlayers.Port, failurePort)
}

func (w *writer) addRuntime(tool, layer, alias string) error {
	if slices.ContainsFunc(w.mounts[layer], func(entry modEntry) bool { return entry.Alias == alias }) {
		return nil
	}

	file, err := portkinds.RuntimeFile(header, tool, layer, alias)
	if err != nil {
		return err
	}

	return w.addPortFiles([]portkinds.File{file})
}

func DirectoriesOfConcreteFunctions(spec *controllers.Spec) []string {
	var directories []string

	for _, port := range spec.ConcretePorts {
		for _, adapter := range port.Adapters {
			directories = append(directories, directoryOf(port.Name, adapter.Name))
		}
	}

	return directories
}

func directoryOf(port, adapter string) string {
	return goldenpath.AdapterDirectory + "/" + rustname.AdapterName(port, adapter)
}

func (w *writer) addConcreteAdapter(port concretePort, declared controllers.ConcreteAdapter) ([]string, error) {
	name := rustname.AdapterName(port.Trait, declared.Name)
	a := concreteAdapter{
		concretePort: port, Directory: directoryOf(port.Trait, declared.Name), Struct: port.Trait + rustname.Pascal(declared.Name), Target: declared.Target,
	}

	config := map[string]cellmanifest.ConfigField{}

	for _, key := range sortedKeys(declared.Config) {
		field := fieldPlan{Name: rustname.RustIdent(key), Expr: rustType(declared.Config[key].Type)}
		if declared.Config[key].Format != "" {
			field.Expr = "std::path::PathBuf"
		}

		config[rustname.Snake(key)] = declared.Config[key]
		a.Config = append(a.Config, field)
	}

	faults, err := a.faults(w.srcDir)
	if err != nil || len(faults) > 0 {
		return faults, err
	}

	if a.Modules, err = modulesOf(w.srcDir, a.Directory); err != nil {
		return nil, err
	}

	content, err := execute(concreteTemplates, "adapter", a)
	if err != nil {
		return nil, err
	}

	w.files = append(w.files, File{Path: a.Directory + "/mod.rs", Content: content})
	w.concrete[name] = mountedDirectory{Name: name, Target: a.Target}
	w.adapt(cellmanifest.Adapter{
		Name: name, Type: a.Struct, Module: rustlayers.Adapter + "::" + name, Implements: port.Trait, Config: config, Fallible: true,
	})

	return nil, nil
}

func (w *writer) directoriesIn(layer string, cells cells) ([]mountedDirectory, error) {
	mounted := []mountedDirectory{}

	for _, name := range cells.mountedIn(layer) {
		if _, taken := w.concrete[name]; taken && layer == rustlayers.Adapter {
			return nil, fmt.Errorf("mounting cell %q: a port of the kind %s uses the same directory, rename one of them", layer+"/"+name, controllers.ConcreteKind)
		}

		if layer == rustlayers.Driver && slices.Contains(w.ownDrivers, name) {
			return nil, fmt.Errorf("mounting cell %q: hexagonal-rust writes this directory itself, rename the cell", layer+"/"+name)
		}

		mounted = append(mounted, mountedDirectory{Name: name})
	}

	if layer == rustlayers.Adapter {
		for _, name := range sortedKeys(w.concrete) {
			mounted = append(mounted, w.concrete[name])
		}
	}

	if layer == rustlayers.Driver {
		for _, name := range w.ownDrivers {
			mounted = append(mounted, mountedDirectory{Name: name})
		}
	}

	slices.SortFunc(mounted, func(a, b mountedDirectory) int { return strings.Compare(a.Name, b.Name) })

	return mounted, nil
}

type writtenPart struct {
	file      string
	signature string
	isRight   func(code string) bool
}

func (a concreteAdapter) faults(srcDir string) ([]string, error) {
	structOf := regexp.MustCompile(`\bpub\s+struct\s+` + a.Struct + `\b`)
	fields := fmt.Sprintf("pub struct %s { .. }, and each field starts with pub(super)", a.Struct)

	parts := []writtenPart{
		{file: controllers.StructFile, signature: fields, isRight: structOf.MatchString},
		a.function(controllers.Open, []fieldPlan{{Name: "config", Expr: a.Struct + "Config"}}, a.Struct),
	}

	for _, m := range a.Methods {
		parts = append(parts, a.function(m.Name, append([]fieldPlan{{Name: "adapter", Expr: "&" + a.Struct}}, m.Takes...), m.Answers))
	}

	var faults []string

	for _, part := range parts {
		file := path.Join(a.Directory, part.file+".rs")

		source, err := os.ReadFile(filepath.Join(srcDir, file))
		if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("reading %s: %w", file, err)
		}

		switch {
		case err != nil:
			faults = append(faults, file+" is missing, create the file with "+part.signature)
		case !part.isRight(rusttext.Code(string(source))):
			faults = append(faults, file+" does not hold the expected code, write "+part.signature)
		}
	}

	return faults, nil
}

func (a concreteAdapter) function(name string, takes []fieldPlan, answers string) writtenPart {
	parameters, types := []string{}, []string{}

	for _, parameter := range takes {
		parameters = append(parameters, parameter.Name+": "+parameter.Expr)
		types = append(types, parameter.Expr)
	}

	answer := "Result<" + answers + ", Cause>"
	wanted := bareType(strings.Join(types, ",") + "->" + answer)

	return writtenPart{
		file:      name,
		signature: fmt.Sprintf("pub fn %s(%s) -> %s", name, strings.Join(parameters, ", "), answer),
		isRight: func(code string) bool {
			written, found := signatureOf(code, name)

			return found && written == wanted
		},
	}
}

var pathOrSpaceRe = regexp.MustCompile(`\s+|(?:\w+\s*::\s*)+`)

func bareType(text string) string {
	return pathOrSpaceRe.ReplaceAllString(text, "")
}

func signatureOf(code, function string) (string, bool) {
	head := regexp.MustCompile(`(?:^|[;}])\s*pub\s+fn\s+` + function + `\s*\(`).FindStringIndex(code)
	if head == nil {
		return "", false
	}

	types := []string{}
	depth, start, isType := 0, 0, false

	for index := head[1]; index < len(code); index++ {
		switch char := code[index]; {
		case char == ':' && depth == 0 && !isType:
			start, isType = index+1, true
		case (char == ',' || char == ')') && depth == 0:
			if isType {
				types = append(types, code[start:index])
			}

			isType = false

			if char == ')' {
				answer, _, _ := strings.Cut(code[index+1:], "{")

				return bareType(strings.Join(types, ",") + answer), true
			}
		case strings.IndexByte("([<{", char) >= 0:
			depth++
		case strings.IndexByte(")]>}", char) >= 0:
			depth--
		}
	}

	return "", false
}

var concreteTemplates = template.Must(template.New("concrete").Parse(`
{{- define "parameters" }}{{ range . }}, {{ .Name }}: {{ .Expr }}{{ end }}{{ end -}}

{{- define "port" -}}
{{ .Header }}

#[derive(Debug, thiserror::Error)]
pub enum {{ .Trait }}Error {
    #[error("calling {function:?} on the {{ .Snake }} port")]
    Call {
        function: &'static str,
        #[source]
        source: Box<dyn std::error::Error + Send + Sync>,
    },
}

#[cfg_attr(test, mockall::automock)]
pub trait {{ .Trait }}: Send + Sync {
{{- $trait := .Trait }}
{{- range .Methods }}
    fn {{ .Name }}(&self{{ template "parameters" .Takes }}) -> Result<{{ .Answers }}, {{ $trait }}Error>;
{{- end }}
}
{{ end -}}

{{- define "adapter" -}}
{{ .Header }}
{{ range .Modules }}
#[forbid(dead_code)]
mod {{ . }};
{{- end }}

use self::adapter::{{ .Struct }};
use crate::port::failure::Cause;
use crate::port::{{ .Snake }}::{{ "{" }}{{ .Trait }}, {{ .Trait }}Error{{ "}" }};

pub struct {{ .Struct }}Config {
{{- range .Config }}
    pub {{ .Name }}: {{ .Expr }},
{{- end }}
}
{{ $struct := .Struct }}{{ $trait := .Trait }}
const OPEN: fn({{ .Struct }}Config) -> Result<{{ .Struct }}, Cause> = open::open;
{{- range .Methods }}
#[allow(clippy::type_complexity)]
const {{ .Const }}: fn(&{{ $struct }}{{ range .Takes }}, {{ .Expr }}{{ end }}) -> Result<{{ .Answers }}, Cause> = {{ .Name }}::{{ .Name }};
{{- end }}

fn failed(function: &'static str) -> impl FnOnce(Cause) -> {{ .Trait }}Error {
    move |source| {{ .Trait }}Error::Call {
        function,
        source: Box::new(source),
    }
}

pub fn new(config: {{ .Struct }}Config) -> Result<impl {{ .Trait }}, {{ .Trait }}Error> {
    OPEN(config).map_err(failed("open"))
}

impl {{ .Trait }} for {{ .Struct }} {
{{- range $i, $method := .Methods }}
{{- if $i }}
{{ end }}
    fn {{ .Name }}(&self{{ template "parameters" .Takes }}) -> Result<{{ .Answers }}, {{ $trait }}Error> {
        {{ .Const }}(self{{ range .Takes }}, {{ .Name }}{{ end }}).map_err(failed("{{ .Name }}"))
    }
{{- end }}
}
{{ end -}}
`))
