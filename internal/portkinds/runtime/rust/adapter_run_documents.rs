{{ .Header }}

use std::collections::BTreeMap;

use rust_lsp_common::types::document::Place;
use rust_lsp_common::types::node::Node;
use rust_lsp_common::types::schema::Kind;
use rust_lsp_common::util::wording;

pub const OPENAPI: &str = {{ quote .OpenAPI }};

pub struct WrongValue {
    pub place: Place,
    pub message: String,
}

pub trait FromNode: Sized {
    fn from_node(node: &Node) -> Result<Self, WrongValue>;

    fn absent() -> Option<Self> {
        None
    }
}

fn wrong(node: &Node, message: String) -> WrongValue {
    WrongValue {
        place: node.first_place().unwrap_or(Place::START),
        message,
    }
}

fn wrong_type(node: &Node, kind: Kind) -> WrongValue {
    wrong(node, wording::wrong_type(node.text_in_one_line(), kind))
}

fn field<T: FromNode>(node: &Node, key: &str) -> Result<T, WrongValue> {
    match node.get(key) {
        Some(value) => T::from_node(value),
        None => T::absent().ok_or_else(|| wrong(node, wording::missing_key(key))),
    }
}

fn whole_number(text: &str) -> Option<i64> {
    match text.split_at_checked(2) {
        Some(("0x", digits)) => i64::from_str_radix(digits, 16).ok(),
        Some(("0o", digits)) => i64::from_str_radix(digits, 8).ok(),
        _ => text.parse().ok(),
    }
}

impl FromNode for String {
    fn from_node(node: &Node) -> Result<Self, WrongValue> {
        node.text()
            .map(String::from)
            .ok_or_else(|| wrong_type(node, Kind::String))
    }
}

impl FromNode for bool {
    fn from_node(node: &Node) -> Result<Self, WrongValue> {
        match node.text() {
            Some("true" | "True" | "TRUE") => Ok(true),
            Some("false" | "False" | "FALSE") => Ok(false),
            _ => Err(wrong_type(node, Kind::Boolean)),
        }
    }
}

impl FromNode for i64 {
    fn from_node(node: &Node) -> Result<Self, WrongValue> {
        let text = node.text().ok_or_else(|| wrong_type(node, Kind::Integer))?;
        whole_number(text).ok_or_else(|| {
            let (least, most) = (Self::MIN, Self::MAX);
            wrong(node, format!("the value {text} does not fit into 64 bits, write a number from {least} to {most}"))
        })
    }
}

impl FromNode for f64 {
    fn from_node(node: &Node) -> Result<Self, WrongValue> {
        let text = node.text().ok_or_else(|| wrong_type(node, Kind::Number))?;
        let written = text.to_lowercase().replace(".inf", "inf").replace(".nan", "nan");
        let number = match written.split_at_checked(2) {
            Some(("0x", digits)) => number_in_base(digits, 16),
            Some(("0o", digits)) => number_in_base(digits, 8),
            _ => written.parse().ok(),
        };
        let number = number.ok_or_else(|| wrong_type(node, Kind::Number))?;
        if number.is_infinite() && !written.ends_with("inf") {
            let (least, most) = (Self::MIN, Self::MAX);
            return Err(wrong(
                node,
                format!("the value {text} does not fit into 64 bits, write a number between {least:e} and {most:e}"),
            ));
        }
        Ok(number)
    }
}

fn number_in_base(digits: &str, base: u32) -> Option<f64> {
    digits.chars().try_fold(0.0, |number, digit| {
        Some(number * f64::from(base) + f64::from(digit.to_digit(base)?))
    })
}

impl<T: FromNode> FromNode for Option<T> {
    fn from_node(node: &Node) -> Result<Self, WrongValue> {
        if node.is_null() {
            return Ok(None);
        }
        T::from_node(node).map(Some)
    }

    fn absent() -> Option<Self> {
        Some(None)
    }
}

impl<T: FromNode> FromNode for Vec<T> {
    fn from_node(node: &Node) -> Result<Self, WrongValue> {
        node.items().iter().map(T::from_node).collect()
    }
}

impl<T: FromNode> FromNode for BTreeMap<String, T> {
    fn from_node(node: &Node) -> Result<Self, WrongValue> {
        let entry = |(key, value): &(Node, Node)| Ok((String::from_node(key)?, T::from_node(value)?));
        node.entries().iter().map(entry).collect()
    }
}
{{ range .Schemas }}
impl FromNode for {{ $.CratePath }}types::{{ .Snake }}::{{ .Name }} {
    fn from_node(node: &Node) -> Result<Self, WrongValue> {
{{- if .Choices }}
        match node.get({{ quote .Discriminator }}).and_then(Node::text) {
{{- range .Choices }}
            Some({{ quote .Word }}) => FromNode::from_node(node).map(Self::{{ .Variant }}),
{{- end }}
            _ => Err(wrong(node, wording::missing_key({{ quote .Discriminator }}))),
        }
{{- else }}
        Ok(Self {
{{- range .Fields }}
            {{ .Ident }}: field(node, {{ quote .Name }})?,
{{- end }}
        })
{{- end }}
    }
}
{{ end -}}
