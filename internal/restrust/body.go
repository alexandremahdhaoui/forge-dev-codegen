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

package restrust

import (
	"fmt"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type bodyView struct {
	Const      string
	Properties []propertyView
}

type propertyView struct {
	Name     string
	Required bool
	Shape    string
}

func shapeConst(name string) string { return rustname.Upper(name) + "_BODY" }

func shapeOfBody(ft fieldType) string {
	shape := map[string]string{
		"boolean": "Shape::Flag",
		"integer": "Shape::Integer",
		"number":  "Shape::Number",
		"string":  "Shape::Text",
		"value":   "Shape::Any",
	}[ft.Kind]

	switch ft.Kind {
	case "array":
		shape = "Shape::List(&" + shapeOfBody(*ft.Item) + ")"
	case "map":
		shape = "Shape::Map(&" + shapeOfBody(*ft.Item) + ")"
	case "ref":
		shape = "Shape::Object(&" + shapeConst(ft.Ref) + ")"
	}

	if ft.Nullable {
		return "Shape::OrNull(&" + shape + ")"
	}

	return shape
}

func (v *driverView) needBody(name string, fieldsByType map[string][]Field) {
	if slices.ContainsFunc(v.Bodies, func(b bodyView) bool { return b.Const == shapeConst(name) }) {
		return
	}

	at := len(v.Bodies)
	v.Bodies = append(v.Bodies, bodyView{Const: shapeConst(name)})

	properties := []propertyView{}

	for _, f := range fieldsByType[name] {
		shape := f.Type
		shape.Nullable = shape.Nullable || f.Optional
		properties = append(properties, propertyView{Name: f.Name, Required: !f.Optional, Shape: shapeOfBody(shape)})

		for inner := &shape; inner != nil; inner = inner.Item {
			if inner.Kind == "ref" {
				v.needBody(inner.Ref, fieldsByType)
			}
		}
	}

	v.Bodies[at].Properties = properties
}

func readsBody(name, invalid string) string {
	return fmt.Sprintf("let body: %s = read_body(body, &Shape::Object(&%s), %s)?;", wireName(name), shapeConst(name), invalid)
}

const bodyTemplate = `
{{- define "bodies" }}
{{- range .Bodies }}

static {{ .Const }}: &[Property] = &[
{{- range .Properties }}
    Property {
        name: "{{ .Name }}",
        required: {{ .Required }},
        shape: {{ .Shape }},
    },
{{- end }}
];
{{- end }}

#[allow(dead_code)]
enum Shape {
    Any,
    Flag,
    Integer,
    List(&'static Shape),
    Map(&'static Shape),
    Number,
    Object(&'static &'static [Property]),
    OrNull(&'static Shape),
    Text,
}

struct Property {
    name: &'static str,
    required: bool,
    shape: Shape,
}

impl Shape {
    fn fault(&self, value: &serde_json::Value, place: &str) -> Option<(String, &'static str)> {
        use serde_json::Value;

        let fault = match (self, value) {
            (Self::Any, _)
            | (Self::Flag, Value::Bool(_))
            | (Self::Number, Value::Number(_))
            | (Self::OrNull(_), Value::Null)
            | (Self::Text, Value::String(_)) => return None,
            (Self::Integer, Value::Number(number)) if number.is_i64() => return None,
            (Self::OrNull(shape), _) => return shape.fault(value, place),
            (Self::List(item), Value::Array(held)) => {
                return held.iter().find_map(|value| item.fault(value, &format!("{place}[]")));
            }
            (Self::Map(item), Value::Object(held)) => {
                return held.values().find_map(|value| item.fault(value, &format!("{place}.*")));
            }
            (Self::Object(properties), Value::Object(held)) => {
                return properties.iter().find_map(|property| property.fault(held.get(property.name), place));
            }
            (Self::Flag, _) => "the value is not a boolean",
            (Self::Integer, _) => "the value is not an integer",
            (Self::List(_), _) => "the value is not a list",
            (Self::Map(_) | Self::Object(_), _) => "the value is not an object",
            (Self::Number, _) => "the value is not a number",
            (Self::Text, _) => "the value is not a text",
        };

        Some((if place.is_empty() { "body" } else { place }.to_string(), fault))
    }
}

impl Property {
    fn fault(&self, value: Option<&serde_json::Value>, object: &str) -> Option<(String, &'static str)> {
        let place = if object.is_empty() {
            self.name.to_string()
        } else {
            format!("{object}.{}", self.name)
        };

        match value {
            Some(value) => self.shape.fault(value, &place),
            None if self.required => Some((place, "the property is required")),
            None => None,
        }
    }
}

fn read_body<W: serde::de::DeserializeOwned>(
    body: Result<Json<serde_json::Value>, JsonRejection>,
    shape: &Shape,
    invalid: StatusCode,
) -> Result<W, Rejection> {
    let Json(value) = body.map_err(|rejection| {
        let fault = match rejection {
            JsonRejection::JsonSyntaxError(_) => "the text is no JSON",
            JsonRejection::MissingJsonContentType(_) => "the header content-type is not application/json",
            _ => "the text cannot be read",
        };

        reject(rejection.status(), "validation", format!("validating \"body\": {fault}"))
    })?;

    if let Some((place, fault)) = shape.fault(&value, "") {
        return Err(reject(invalid, "validation", format!("validating {place:?}: {fault}")));
    }

    serde_json::from_value(value).map_err(|_| {
        reject(
            invalid,
            "validation",
            "validating \"body\": the value does not fit its schema".to_string(),
        )
    })
}
{{ end -}}
`
