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
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type toolPort struct {
	concreteView

	Client   string
	Version  string
	Texts    string
	Program  string
	Failures []string
	Calls    []toolCall
	Reads    []jsonType
	Writes   []jsonType
}

type toolCall struct {
	concreteMethod

	Inputs []jsonField
	Read   string
}

type jsonType struct {
	Name   string
	Type   string
	Fields []jsonField
}

type jsonField struct {
	JSON       string
	Name       string
	IsOptional bool
	Value      string
}

func (p toolPort) ReadsFields() bool {
	return slices.ContainsFunc(p.Reads, func(t jsonType) bool { return len(t.Fields) > 0 })
}

func (w *writer) addToolPorts(version string) error {
	for _, declared := range w.spec.ToolPorts {
		if err := w.addToolPort(declared, version); err != nil {
			return fmt.Errorf("%s port %q: %w", controllers.ToolKind, declared.Name, err)
		}
	}

	return nil
}

func (w *writer) addToolPort(declared controllers.ToolPort, version string) error {
	if declared.Name == reservedPort {
		return errReservedPort
	}

	user := fmt.Sprintf("the port kind %s", controllers.ToolKind)
	if err := gomodule.CheckLibraries(w.srcDir, user, "golang.org/x/sys"); err != nil {
		return err
	}

	adapter := controllers.ConcreteAdapter{Name: controllers.ToolAdapter, Config: map[string]cellmanifest.ConfigField{
		declared.Program: declared.Config[declared.Program],
	}}
	port := toolPort{
		concreteView: concreteView{
			Header: header, Package: adapterPackage(declared.Name), Port: declared.Name, Types: w.packageOf(w.typesPlace()), Adapter: viewOfAdapter(adapter),
		},
		Client: w.binary, Version: version, Texts: w.packageOf("internal/util/texts"), Program: goname.Exported(declared.Program),
		Failures: []string{"NotStarted", "NoTool", "Refused", "TooSlow", "Ended", "WrongAnswer"},
	}
	types := &jsonTypes{writer: w, port: &port, known: map[string]bool{}}

	for _, tool := range declared.Tools {
		call := toolCall{concreteMethod: w.methodOf(tool)}

		for i, argument := range tool.Takes {
			call.Inputs = append(call.Inputs, types.written(argument.Name, call.Takes[i].Name, argument.Shape))
		}

		switch {
		case tool.Answers == nil:
		case tool.Answers.Kind == controllers.String:
			call.Read = "answer.text()"
		default:
			call.Read = "typedAnswer(answer, " + types.read(*tool.Answers) + ")"
		}

		port.ReadsTypes = port.ReadsTypes || strings.Contains(call.Signature(), w.typesPackage()+".")
		port.Methods = append(port.Methods, call.concreteMethod)
		port.Calls = append(port.Calls, call)
	}

	place := adapterPlace(declared.Name)

	for file, template := range map[string]string{"port": "tool_port", controllers.ToolAdapter: "tool_adapter", "tool_calls": "tool_calls"} {
		if err := w.render(path.Join(place, filePrefix+file+".go"), template+".go.tmpl", port); err != nil {
			return err
		}
	}

	w.ports = append(w.ports, cellmanifest.Port{Trait: declared.Name, Module: "port"})
	w.provideAdapter(declared.Name, adapter, port.concreteView)

	return nil
}

type jsonTypes struct {
	writer *writer
	port   *toolPort
	known  map[string]bool
}

func (t *jsonTypes) isNew(function string) bool {
	isKnown := t.known[function]
	t.known[function] = true

	return !isKnown
}

func (t *jsonTypes) written(name, value string, shape controllers.Shape) jsonField {
	field := jsonField{JSON: name, Name: value, IsOptional: shape.Kind == controllers.Optional}
	if field.IsOptional {
		value, shape = "*"+value, *shape.Item
	}

	field.Value = t.write(value, shape)

	return field
}

func (t *jsonTypes) write(value string, shape controllers.Shape) string {
	function := map[controllers.Kind]string{controllers.List: "writeList", controllers.Map: "writeMap", controllers.Optional: "writeOptional"}[shape.Kind]
	if function != "" {
		return function + "(" + value + ", func(value " + t.writer.goType(*shape.Item) + ") any { return " + t.write("value", *shape.Item) + " })"
	}

	declared, _ := t.writer.spec.Type(shape.Type)
	if shape.Kind != controllers.Named || declared.IsEnum() {
		return value
	}

	function = "writeType" + shape.Type
	if t.isNew(function) {
		written := jsonType{Name: shape.Type, Type: t.writer.goType(shape)}
		for _, field := range declared.Fields {
			written.Fields = append(written.Fields, t.written(field.Name, "value."+goname.Exported(field.Name), field.Shape))
		}

		t.port.Writes = append(t.port.Writes, written)
	}

	return function + "(" + value + ")"
}

func (t *jsonTypes) read(shape controllers.Shape) string {
	function := map[controllers.Kind]string{controllers.List: "readList", controllers.Map: "readMap", controllers.Optional: "readOptional"}[shape.Kind]
	if function != "" {
		return function + "(" + t.read(*shape.Item) + ")"
	}

	if shape.Kind != controllers.Named {
		return "readValue[" + t.writer.goType(shape) + "](" + configgen.Quote(string(shape.Kind)) + ")"
	}

	declared, _ := t.writer.spec.Type(shape.Type)
	if declared.IsEnum() {
		values := []string{}
		for _, value := range declared.Values {
			values = append(values, t.writer.typesPackage()+"."+declared.Name+goname.Exported(value))
		}

		return "readOneOf(" + strings.Join(values, ", ") + ")"
	}

	function = "readType" + shape.Type
	if t.isNew(function) {
		read := jsonType{Name: shape.Type, Type: t.writer.goType(shape)}
		for _, field := range declared.Fields {
			read.Fields = append(read.Fields, jsonField{
				JSON: field.Name, Name: "value." + goname.Exported(field.Name), IsOptional: field.Shape.Kind == controllers.Optional, Value: t.readField(field.Shape),
			})
		}

		t.port.Reads = append(t.port.Reads, read)
	}

	return function
}

func (t *jsonTypes) readField(shape controllers.Shape) string {
	if shape.Kind == controllers.Optional && shape.Item.Kind == controllers.Optional {
		return "readPresent(" + t.read(*shape.Item) + ")"
	}

	return t.read(shape)
}
