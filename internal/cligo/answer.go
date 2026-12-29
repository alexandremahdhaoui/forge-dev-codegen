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

package cligo

import (
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
)

type answerWriter struct {
	program controllers.Spec
	types   string
	names   map[string]bool
	written []answerView
}

func (w *answerWriter) add(name string) {
	if w.names[name] {
		return
	}

	w.names[name] = true
	t, _ := w.program.Type(name)
	answer := answerView{Name: name + "Answer", Type: w.types + "." + name}

	for _, choice := range t.Choices {
		w.add(choice.Type)
		answer.Choices = append(answer.Choices, answerChoice{Name: choice.Variant, Value: "new" + choice.Type + "Answer(*value." + choice.Variant + ")"})
	}

	for _, f := range t.Fields {
		field := answerField{Name: goname.Exported(f.Name), Type: w.typeOf(f.Shape), JSON: f.Name}
		field.Value = w.convert("value."+field.Name, f.Shape)

		if f.Secret {
			field.Type, field.Value = "string", configgen.Quote(secretOutside)
		}

		answer.Fields = append(answer.Fields, field)
	}

	w.written = append(w.written, answer)
}

func (w *answerWriter) isPlain(shape controllers.Shape) bool {
	switch shape.Kind {
	case controllers.List, controllers.Map, controllers.Optional:
		return w.isPlain(*shape.Item)
	case controllers.Named:
		return false
	default:
		return true
	}
}

func (w *answerWriter) typeOf(shape controllers.Shape) string {
	switch shape.Kind {
	case controllers.List:
		return "[]" + w.typeOf(*shape.Item)
	case controllers.Map:
		return "map[string]" + w.typeOf(*shape.Item)
	case controllers.Optional:
		return "*" + w.typeOf(*shape.Item)
	case controllers.Named:
		if t, _ := w.program.Type(shape.Type); t.IsEnum() {
			return "string"
		}

		return shape.Type + "Answer"
	default:
		return shape.Go("")
	}
}

func (w *answerWriter) convert(value string, shape controllers.Shape) string {
	if w.isPlain(shape) && shape.Kind != controllers.List {
		return value
	}

	switch shape.Kind {
	case controllers.List:
		return "listOf(" + value + ", " + w.function(*shape.Item) + ")"
	case controllers.Map:
		return "mapOf(" + value + ", " + w.function(*shape.Item) + ")"
	case controllers.Optional:
		return "optionalOf(" + value + ", " + w.function(*shape.Item) + ")"
	default:
		if t, _ := w.program.Type(shape.Type); t.IsEnum() {
			return "string(" + value + ")"
		}

		w.add(shape.Type)

		return "new" + shape.Type + "Answer(" + value + ")"
	}
}

func (w *answerWriter) function(shape controllers.Shape) string {
	return "func(value " + shape.Go(w.types+".") + ") " + w.typeOf(shape) + " { return " + w.convert("value", shape) + " }"
}
