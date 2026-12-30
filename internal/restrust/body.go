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
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type bodyView struct {
	Const      string
	Properties []propertyView
}

func (b bodyView) HoldsLimitOfANumber() bool {
	return slices.ContainsFunc(b.Properties, func(p propertyView) bool { return strings.Contains(p.Shape, "Shape::Between(") })
}

type propertyView struct {
	Name     string
	Required bool
	Shape    string
}

func shapeConst(name string) string { return rustname.Upper(name) + "_BODY" }

type shapes struct {
	Bodies          []bodyView
	Helpers         []string
	ChecksParameter bool
}

func (v *shapes) shapeOf(ft restapi.FieldType) string {
	shape := map[string]string{
		"boolean": "Shape::Flag",
		"value":   "Shape::Any",
	}[ft.Kind]

	switch ft.Kind {
	case "integer":
		shape = shapeOfInteger(ft.Bounds)
	case "number":
		shape = shapeOfNumber(ft.Bounds)
	case "string":
		shape = shapeOfText(ft.Bounds)

		v.Helpers = append(v.Helpers, checksOfFormats[ft.Bounds.Format].helpers...)
		slices.Sort(v.Helpers)
		v.Helpers = slices.Compact(v.Helpers)
	case "array":
		shape = "Shape::List(&" + v.shapeOf(*ft.Item) + ")"
	case "map":
		shape = "Shape::Map(&" + v.shapeOf(*ft.Item) + ")"
	case "ref":
		shape = "Shape::Object(&" + shapeConst(ft.Ref) + ")"
	}

	if ft.Nullable {
		return "Shape::OrNull(&" + shape + ")"
	}

	return shape
}

func (v *shapes) checkOfAParameter(name, ident, kind string, bounds restapi.Bounds, optional bool) []string {
	shape := v.shapeOf(restapi.FieldType{Kind: kind, Bounds: bounds})
	if shape == "Shape::Text" || shape == "Shape::Integer" {
		return nil
	}

	v.ChecksParameter = true

	value, borrowed := ident, ident
	if optional {
		value = "value"
	}

	if kind == "string" {
		value, borrowed = value+".as_str()", "&"+ident
	}

	line := fmt.Sprintf("check_parameter(%q, %s, &%s)?;", name, value, shape)
	if optional {
		line = "if let Some(value) = " + borrowed + " { " + line + " }"
	}

	return []string{line}
}

func (v *shapes) needBody(name string, fieldsByType map[string][]restapi.Field) {
	if slices.ContainsFunc(v.Bodies, func(b bodyView) bool { return b.Const == shapeConst(name) }) {
		return
	}

	at := len(v.Bodies)
	v.Bodies = append(v.Bodies, bodyView{Const: shapeConst(name)})

	properties := []propertyView{}

	for _, f := range fieldsByType[name] {
		shape := f.Type
		shape.Nullable = shape.Nullable || f.Optional
		properties = append(properties, propertyView{Name: f.Name, Required: !f.Optional, Shape: v.shapeOf(shape)})

		for inner := &shape; inner != nil; inner = inner.Item {
			if inner.Kind == "ref" {
				v.needBody(inner.Ref, fieldsByType)
			}
		}
	}

	v.Bodies[at].Properties = properties
}

func readsBody(name string) string {
	return fmt.Sprintf("let body: %s = read_body(running.operation, body, &Shape::Object(&%s))?;", restapi.WireName(name), shapeConst(name))
}

const bodyTemplate = `
{{- define "shapes" }}
{{- range .Bodies }}
{{ if .HoldsLimitOfANumber }}
#[allow(clippy::approx_constant)]
{{- end }}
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
    Between(f64, f64, &'static str),
    Flag,
    Format(&'static str, fn(&str) -> bool),
    Integer,
    List(&'static Shape),
    Map(&'static Shape),
    Number,
    Object(&'static &'static [Property]),
    OrNull(&'static Shape),
    Text,
    Within(i64, i64, &'static str),
}

#[allow(dead_code)]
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
            (Self::Format(fault, is_right), Value::String(text)) => {
                if is_right(text) {
                    return None;
                }

                fault
            }
            (Self::Within(floor, ceiling, fault), Value::Number(number)) if number.is_i64() => {
                if number.as_i64().is_some_and(|number| (*floor..=*ceiling).contains(&number)) {
                    return None;
                }

                fault
            }
            (Self::Between(lowest, highest, fault), Value::Number(number)) => {
                if number.as_f64().is_some_and(|number| (*lowest..=*highest).contains(&number)) {
                    return None;
                }

                fault
            }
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
            (Self::Integer | Self::Within(..), _) => "the value is not an integer",
            (Self::List(_), _) => "the value is not a list",
            (Self::Map(_) | Self::Object(_), _) => "the value is not an object",
            (Self::Number | Self::Between(..), _) => "the value is not a number",
            (Self::Format(..) | Self::Text, _) => "the value is not a text",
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
{{- range .Helpers }}

{{ . }}
{{- end }}
{{- if .Bodies }}

fn read_value<W: serde::de::DeserializeOwned>(value: serde_json::Value, shape: &Shape) -> Result<W, String> {
    if let Some((place, fault)) = shape.fault(&value, "") {
        return Err(format!("validating {place:?}: {fault}"));
    }

    serde_json::from_value(value).map_err(|_| "validating \"body\": the value does not fit its schema".to_string())
}
{{- end }}
{{- if .ChecksParameter }}

fn check_parameter(name: &str, value: impl Into<serde_json::Value>, shape: &Shape) -> Result<(), Rejection> {
    match shape.fault(&value.into(), name) {
        Some((place, fault)) => Err(not_valid(format!("validating {place:?}: {fault}"))),
        None => Ok(()),
    }
}
{{- end }}
{{ end -}}

{{- define "read_body" }}
const LONGEST_TEXT: usize = 2_097_152;

fn read_body<W: serde::de::DeserializeOwned>(
    operation: &str,
    body: Result<Json<serde_json::Value>, JsonRejection>,
    shape: &Shape,
) -> Result<W, Rejection> {
    let Json(value) = body.map_err(|rejection| {
        let (status, error_type, fault) = match rejection {
            JsonRejection::MissingJsonContentType(_) => {
                ({{ ofTheServer "contentTypeNotJson" }}, "the header content-type is not application/json")
            }
            JsonRejection::JsonSyntaxError(_) => ({{ ofTheServer "requestNotValid" }}, "the text is no JSON"),
            other if other.status() == StatusCode::PAYLOAD_TOO_LARGE => {
                eprintln!("{}", crate::types::logs::warn(format_args!("refusing {operation}: the text is longer than the limit of {LONGEST_TEXT} bytes")));

                ({{ ofTheServer "bodyTooLarge" }}, "the text cannot be read")
            }
            _ => ({{ ofTheServer "requestNotValid" }}, "the text cannot be read"),
        };

        reject(status, error_type, format!("validating \"body\": {fault}"))
    })?;

    read_value(value, shape).map_err(not_valid)
}
{{ end -}}
`
