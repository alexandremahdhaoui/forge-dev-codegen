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
	Bodies  []bodyView
	Helpers []string

	patterns []string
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
		shape = v.shapeOfText(ft.Bounds)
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

const bodyTemplate = `
{{- define "mistakes" }}
const MOST_LISTED_MISTAKES: usize = {{ mostListedMistakes }};

const MUST_BE_PRESENT: &str = "{{ mustBePresent }}";

#[allow(dead_code)]
enum PlaceOfAValue {
    Body(String),
    Parameter(String),
}

impl std::fmt::Display for PlaceOfAValue {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Parameter(name) => write!(formatter, "value {name}"),
            Self::Body(pointer) => match pointer.strip_prefix('/') {
                Some(path) => write!(formatter, "value {path}"),
                None => formatter.write_str("body"),
            },
        }
    }
}

#[derive(Default)]
struct Mistakes {
    count: usize,
    listed: Vec<serde_json::Value>,
}

impl Mistakes {
    fn add(&mut self, place: &PlaceOfAValue, must: &str) {
        self.count += 1;

        if self.count > MOST_LISTED_MISTAKES {
            return;
        }

        let error_type = match must {
            MUST_BE_PRESENT => "{{ valueIsMissing }}",
            _ => "{{ valueHasWrongForm }}",
        };
        let detail = format!("The {place} {must}.");

        self.listed.push(match place {
            PlaceOfAValue::Body(pointer) => serde_json::json!({"type": error_type, "detail": detail, "pointer": format!("#{pointer}")}),
            PlaceOfAValue::Parameter(name) => serde_json::json!({"type": error_type, "detail": detail, "parameter": name}),
        });
    }
}
{{ end -}}

{{- define "shapes" }}
{{- range .Patterns }}
{{ . }}
{{- end }}
{{- if .Patterns }}

fn compiled(pattern: &str) -> Regex {
    RegexBuilder::new(pattern)
        .size_limit(usize::MAX)
        .build()
        .expect("rest-rust compiled the pattern at generation")
}
{{- end }}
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

type Rule = (&'static str, fn(&str) -> bool);

#[allow(dead_code)]
enum Shape {
    Any,
    Between(f64, f64, &'static str),
    Flag,
    Integer,
    List(&'static Shape),
    Map(&'static Shape),
    Number,
    Object(&'static &'static [Property]),
    OrNull(&'static Shape),
    Text(&'static [Rule]),
    Within(i64, i64, &'static str),
}

#[allow(dead_code)]
struct Property {
    name: &'static str,
    required: bool,
    shape: Shape,
}

impl Shape {
    fn check(&self, value: &serde_json::Value, place: &PlaceOfAValue, found: &mut Mistakes) {
        use serde_json::Value;

        let must = match (self, value) {
            (Self::Any, _) | (Self::Flag, Value::Bool(_)) | (Self::Number, Value::Number(_)) | (Self::OrNull(_), Value::Null) => return,
            (Self::Integer, Value::Number(number)) if number.is_i64() => return,
            (Self::Text(rules), Value::String(text)) => match rules.iter().find(|(_, holds)| !holds(text)) {
                Some((must, _)) => must,
                None => return,
            },
            (Self::Within(floor, ceiling, must), Value::Number(number)) if number.is_i64() => {
                if number.as_i64().is_some_and(|number| (*floor..=*ceiling).contains(&number)) {
                    return;
                }

                must
            }
            (Self::Between(lowest, highest, must), Value::Number(number)) => {
                if number.as_f64().is_some_and(|number| (*lowest..=*highest).contains(&number)) {
                    return;
                }

                must
            }
            (Self::OrNull(shape), _) => return shape.check(value, place, found),
            (Self::List(item), Value::Array(held)) => {
                for (at, value) in held.iter().enumerate() {
                    item.check(value, &place.inside(&at.to_string()), found);
                }

                return;
            }
            (Self::Map(item), Value::Object(held)) => {
                for (name, value) in held {
                    item.check(value, &place.inside(name), found);
                }

                return;
            }
            (Self::Object(properties), Value::Object(held)) => {
                for property in properties.iter() {
                    match held.get(property.name) {
                        Some(value) => property.shape.check(value, &place.inside(property.name), found),
                        None if property.required => found.add(&place.inside(property.name), MUST_BE_PRESENT),
                        None => {}
                    }
                }

                return;
            }
            (Self::Flag, _) => "{{ mustBeAFlag }}",
            (Self::Integer | Self::Within(..), _) => "{{ mustBeAnInteger }}",
            (Self::List(_), _) => "{{ mustBeAList }}",
            (Self::Map(_) | Self::Object(_), _) => "{{ mustBeAnObject }}",
            (Self::Number | Self::Between(..), _) => "{{ mustBeANumber }}",
            (Self::Text(_), _) => "{{ mustBeAText }}",
        };

        found.add(place, must);
    }
}

impl PlaceOfAValue {
    fn inside(&self, name: &str) -> Self {
        let mut place = self.pointer().to_string();
        place.push('/');

        for letter in name.bytes() {
            match letter {
                b'~' => place.push_str("~0"),
                b'/' => place.push_str("~1"),
                b'a'..=b'z' | b'A'..=b'Z' | b'0'..=b'9' => place.push(char::from(letter)),
                _ if b"-._!$&'()*+,;=:@?".contains(&letter) => place.push(char::from(letter)),
                _ => place.push_str(&format!("%{letter:02X}")),
            }
        }

        Self::Body(place)
    }

    fn pointer(&self) -> &str {
        match self {
            Self::Body(pointer) | Self::Parameter(pointer) => pointer,
        }
    }
}
{{- range .Helpers }}

{{ . }}
{{- end }}
{{ end -}}

{{- define "read_body" }}
const LONGEST_TEXT: usize = 2_097_152;

impl Mistakes {
    fn body(&mut self, operation: &str, body: Result<Json<serde_json::Value>, JsonRejection>, shape: &Shape) -> Result<serde_json::Value, Rejection> {
        let must = match body {
            Ok(Json(value)) => {
                shape.check(&value, &PlaceOfAValue::Body(String::new()), self);

                return Ok(value);
            }
            Err(JsonRejection::MissingJsonContentType(_)) => return Err(standard_error({{ standard "unsupportedMediaType" }})),
            Err(other) if other.status() == StatusCode::PAYLOAD_TOO_LARGE => {
                eprintln!("refusing {operation}: the text is longer than the limit of {LONGEST_TEXT} bytes");

                return Err(standard_error({{ standard "contentTooLarge" }}));
            }
            Err(JsonRejection::JsonSyntaxError(_)) => "{{ mustBeJSON }}",
            Err(_) => "{{ mustBeReadable }}",
        };

        self.add(&PlaceOfAValue::Body(String::new()), must);

        Ok(serde_json::Value::Null)
    }
}

fn fitting<W: serde::de::DeserializeOwned>(body: serde_json::Value) -> Result<W, Rejection> {
    serde_json::from_value(body).map_err(|_| {
        let mut found = Mistakes::default();
        found.add(&PlaceOfAValue::Body(String::new()), "{{ mustFit }}");

        found.rejection()
    })
}
{{ end -}}

{{- define "read_answer" }}
fn read_value<W: serde::de::DeserializeOwned>(value: serde_json::Value, shape: &Shape) -> Result<W, String> {
    let mut found = Mistakes::default();
    shape.check(&value, &PlaceOfAValue::Body(String::new()), &mut found);

    if found.count > 0 {
        return Err(sentences_of(&found.listed).join(" "));
    }

    serde_json::from_value(value).map_err(|_| "The body {{ mustFit }}.".to_string())
}
{{ end -}}
`
