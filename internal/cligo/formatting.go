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
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
)

type dataWriter struct {
	program controllers.Spec
	types   string
	written []answerView
}

func (w *dataWriter) add(types []controllers.Type) {
	for _, t := range types {
		if t.IsEnum() || slices.ContainsFunc(w.written, func(v answerView) bool { return v.Name == t.Name }) {
			continue
		}

		data := answerView{Name: t.Name, Type: w.types + "." + t.Name}
		for _, choice := range t.Choices {
			data.Choices = append(data.Choices, answerChoice{Name: choice.Variant, Value: "dataOf" + choice.Type + "(*value." + choice.Variant + ")"})
		}

		for _, f := range t.Fields {
			data.Fields = append(data.Fields, answerField{JSON: f.Name, Value: w.convert("value."+goname.Exported(f.Name), f.Shape)})
		}

		w.written = append(w.written, data)
	}
}

func (w *dataWriter) isEnum(shape controllers.Shape) bool {
	t, _ := w.program.Type(shape.Type)

	return shape.Kind == controllers.Named && t.IsEnum()
}

func (w *dataWriter) convert(value string, shape controllers.Shape) string {
	switch shape.Kind {
	case controllers.String:
		return "formattingtypes.Text(" + value + ")"
	case controllers.List:
		return "formattingtypes.List(" + value + ", " + w.function(*shape.Item) + ")"
	case controllers.Map:
		return "formattingtypes.Map(" + value + ", " + w.function(*shape.Item) + ")"
	case controllers.Optional:
		return "formattingtypes.Optional(" + value + ", " + w.function(*shape.Item) + ")"
	case controllers.Named:
		if w.isEnum(shape) {
			return "string(" + value + ")"
		}

		return "dataOf" + shape.Type + "(" + value + ")"
	default:
		return value
	}
}

func (w *dataWriter) function(shape controllers.Shape) string {
	switch {
	case shape.Kind == controllers.String:
		return "formattingtypes.Text"
	case shape.Kind == controllers.Named && !w.isEnum(shape):
		return "dataOf" + shape.Type
	default:
		return "func(value " + shape.Go(w.types+".") + ") any { return " + w.convert("value", shape) + " }"
	}
}
