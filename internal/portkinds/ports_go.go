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

package portkinds

import (
	"fmt"
	"path"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type GoPlace struct {
	Header     string
	Package    string
	Types      string
	JSONValues string
}

type goPortData struct {
	GoPlace

	Port     portData
	Methods  []goMethod
	Spec     map[string]goSchema
	Settings map[string]any
}

type goMethod struct {
	Name    string
	Args    string
	Answers string
}

type goSchema struct {
	goProperty

	Name       string
	Properties []goProperty
}

type goProperty struct {
	Name   string
	Field  string
	Config string
}

func goSchemaOf(types string, schema Schema) goSchema {
	written := goSchema{Name: types + "." + schema.Name}
	for _, property := range schema.Properties {
		written.Properties = append(written.Properties, goProperty{Name: property.Name, Field: goname.Exported(property.Name), Config: goname.Exported(property.Field)})
	}

	written.goProperty = written.Properties[0]

	return written
}

func (d goPortData) UsesTypes() bool { return len(d.Spec) > 0 }

func (p Port) CheckLibraries(root string) error {
	for _, adapter := range p.adapters {
		user := fmt.Sprintf("the adapter %s of the port %s", adapter.kind, p.Name)
		if err := gomodule.CheckLibraries(root, user, p.body.Crates[adapter.kind]...); err != nil {
			return err
		}
	}

	return nil
}

func (p Port) GoFiles(place GoPlace) ([]File, error) {
	data := goPortData{GoPlace: place, Port: portData{Name: p.Name, Snake: p.Snake, Error: p.Error}, Spec: map[string]goSchema{}}

	for setting, schema := range p.schemas {
		data.Spec[setting] = goSchemaOf(path.Base(place.Types), schema)
	}

	typeOf := func(name string) string {
		if schema, held := data.Spec[name]; held {
			return schema.Name
		}

		return name
	}

	for _, method := range p.methods {
		written := goMethod{Name: goname.Exported(method.Name), Args: "ctx context.Context", Answers: typeOf(method.Answers)}
		for _, argument := range method.Takes {
			written.Args += ", " + argument.Name + " " + typeOf(argument.Type)
		}

		if p.Error != "" {
			written.Answers = "(" + written.Answers + ", error)"
		}

		data.Methods = append(data.Methods, written)
	}

	files := []File{}
	add := func(body *template.Template, name, file string) error {
		var content strings.Builder
		if err := body.ExecuteTemplate(&content, name, data); err != nil {
			return fmt.Errorf("rendering %s of the %s port %q: %w", file, p.Kind, p.Name, err)
		}

		files = append(files, File{Origin: filePrefixOfGo + file + ".go", Content: content.String()})

		return nil
	}

	if err := add(goPort, "port", "port"); err != nil {
		return nil, err
	}

	for _, adapter := range p.adapters {
		data.Settings = adapter.settings
		if err := add(p.body.body, adapter.kind, adapter.kind); err != nil {
			return nil, err
		}
	}

	return files, nil
}

func (p Port) GoAdapters() []cellmanifest.Adapter {
	adapters := make([]cellmanifest.Adapter, 0, len(p.adapters))
	for _, adapter := range p.adapters {
		adapters = append(adapters, cellmanifest.Adapter{
			Name: rustname.AdapterName(p.Name, adapter.kind), Type: goname.Exported(adapter.kind), Module: "adapter",
			Implements: p.Name, Config: adapter.config, Fallible: true,
		})
	}

	return adapters
}

var goPort = template.Must(template.New("go").Funcs(runtimeFunctions).Parse(`
{{- define "port" -}}
{{ .Header }}

package {{ .Package }}

import (
	"context"
{{- if .Port.Error }}
	"strconv"
{{- end }}
{{- if .UsesTypes }}

	{{ quote .Types }}
{{- end }}
)

type {{ .Port.Name }} interface {
{{- range .Methods }}
	{{ .Name }}({{ .Args }}) {{ .Answers }}
{{- end }}
}
{{- if .Port.Error }}

type {{ .Port.Error }} struct {
	Method  string
	Refusal string
	Outage  string
	Cause   error
}

func (e *{{ .Port.Error }}) Error() string {
	text := "calling " + strconv.Quote(e.Method) + " on the {{ .Port.Snake }} port: "

	switch {
	case e.Cause == nil:
		return text + "refused: " + e.Refusal
	case e.Outage != "":
		return text + e.Outage + ": " + e.Cause.Error()
	default:
		return text + e.Cause.Error()
	}
}

func (e *{{ .Port.Error }}) Unavailable() string { return e.Outage }

func (e *{{ .Port.Error }}) Unwrap() error { return e.Cause }
{{- end }}
{{ end -}}
`))
