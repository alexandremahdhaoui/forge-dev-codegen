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
	"path"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
)

const jsonValuesPlace = "internal/util/jsonvalues"

type jsonTypes struct {
	Reads  []jsonType
	Writes []jsonType

	writer *writer
	known  map[string]bool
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

func (w *writer) newJSONTypes() *jsonTypes { return &jsonTypes{writer: w, known: map[string]bool{}} }

func (w *writer) addJSONValues() error {
	place := path.Join(jsonValuesPlace, filePrefix+"jsonvalues.go")
	if slices.ContainsFunc(w.files, func(f File) bool { return f.Path == place }) {
		return nil
	}

	return w.render(place, "json_values.go.tmpl", map[string]string{"Header": header})
}

func (t *jsonTypes) ReadsFields() bool {
	return slices.ContainsFunc(t.Reads, func(read jsonType) bool { return len(read.Fields) > 0 })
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
	function := map[controllers.Kind]string{controllers.List: "WriteList", controllers.Map: "WriteMap", controllers.Optional: "WriteOptional"}[shape.Kind]
	if function != "" {
		return "jsonvalues." + function + "(" + value + ", func(value " + t.writer.goType(*shape.Item) + ") any { return " + t.write("value", *shape.Item) + " })"
	}

	if shape.Kind == controllers.Number {
		return "jsonvalues.Number(" + value + ")"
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

		t.Writes = append(t.Writes, written)
	}

	return function + "(" + value + ")"
}

func (w *writer) valuesOf(declared controllers.Type) string {
	values := []string{}
	for _, value := range declared.Values {
		values = append(values, w.typesPackage()+"."+declared.Name+goname.Exported(value))
	}

	return strings.Join(values, ", ")
}

func (t *jsonTypes) read(shape controllers.Shape) string {
	function := map[controllers.Kind]string{controllers.List: "ReadList", controllers.Map: "ReadMap", controllers.Optional: "ReadOptional"}[shape.Kind]
	if function != "" {
		return "jsonvalues." + function + "(" + t.read(*shape.Item) + ")"
	}

	if shape.Kind != controllers.Named {
		return "jsonvalues.ReadValue[" + t.writer.goType(shape) + "](" + configgen.Quote(string(shape.Kind)) + ")"
	}

	declared, _ := t.writer.spec.Type(shape.Type)
	if declared.IsEnum() {
		return "jsonvalues.ReadOneOf(" + t.writer.valuesOf(declared) + ")"
	}

	function = "readType" + shape.Type
	if t.isNew(function) {
		read := jsonType{Name: shape.Type, Type: t.writer.goType(shape)}
		for _, field := range declared.Fields {
			read.Fields = append(read.Fields, jsonField{
				JSON: field.Name, Name: "value." + goname.Exported(field.Name), IsOptional: field.Shape.Kind == controllers.Optional, Value: t.readField(field.Shape),
			})
		}

		t.Reads = append(t.Reads, read)
	}

	return function
}

func (t *jsonTypes) readField(shape controllers.Shape) string {
	if shape.Kind == controllers.Optional && shape.Item.Kind == controllers.Optional {
		return "jsonvalues.ReadPresent(" + t.read(*shape.Item) + ")"
	}

	return t.read(shape)
}
