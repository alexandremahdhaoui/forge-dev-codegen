package configgen

import (
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

func emitRust(b Binary) (File, error) {
	return render(rsTmpl, "zz_generated_config.rs", map[string]any{"Header": header("//"), "Binary": b})
}

var rsFuncs = template.FuncMap{
	"pascal": rustname.Pascal,
	"snake":  fieldName,
	"quote":  quote,
	"rstype": func(t Type) string {
		switch t {
		case TypeInt, TypeDuration:
			return "i64"
		case TypeBool:
			return "bool"
		default:
			return "String"
		}
	},
}

var rsTmpl = template.Must(template.New("rs").Funcs(rsFuncs).Parse(`{{.Header}}
//! Config loaders generated from spec.yaml.
//!
//! Precedence is flag then env then default. Durations are integer milliseconds.

#![allow(dead_code)]

use std::collections::HashMap;
use std::env;

/// Errors config loading can produce.
#[derive(Debug)]
pub enum ConfigError {
    MissingRequired(String),
    UnknownFlag(String),
    Parse(String),
}

impl std::fmt::Display for ConfigError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            ConfigError::MissingRequired(k) => write!(f, "resolving {k}"),
            ConfigError::UnknownFlag(k) => write!(f, "checking flag {k:?}"),
            ConfigError::Parse(m) => write!(f, "{m}"),
        }
    }
}

impl std::error::Error for ConfigError {}

/// Parse a Go style duration into whole milliseconds.
fn parse_duration_ms(raw: &str) -> Result<i64, ConfigError> {
    let raw = raw.trim();
    let split = raw
        .find(|c: char| c.is_alphabetic())
        .ok_or_else(|| ConfigError::Parse(format!("parsing duration {raw:?}")))?;

    let (num, unit) = raw.split_at(split);
    let value: f64 = num
        .parse()
        .map_err(|_| ConfigError::Parse(format!("parsing duration {raw:?}")))?;

    let ms = match unit {
        "ns" => value / 1_000_000.0,
        "us" => value / 1_000.0,
        "ms" => value,
        "s" => value * 1_000.0,
        "m" => value * 60_000.0,
        "h" => value * 3_600_000.0,
        _ => return Err(ConfigError::Parse(format!("parsing duration {raw:?}"))),
    };

    Ok(ms as i64)
}

/// Accept the same spellings as Go strconv::ParseBool.
fn parse_bool(raw: &str) -> Result<bool, ConfigError> {
    match raw.trim().to_ascii_lowercase().as_str() {
        "1" | "t" | "true" => Ok(true),
        "0" | "f" | "false" => Ok(false),
        _ => Err(ConfigError::Parse(format!("parsing bool {raw:?}"))),
    }
}

/// Read --key=value and --key value and bare --flag for bools.
fn parse_flags(
    args: &[String],
    known: &HashMap<&str, bool>,
) -> Result<HashMap<String, String>, ConfigError> {
    let mut out = HashMap::new();
    let mut i = 0;

    while i < args.len() {
        let arg = &args[i];
        if !arg.starts_with("--") {
            i += 1;
            continue;
        }

        let body = &arg[2..];
        let (name, value) = match body.split_once('=') {
            Some((n, v)) => (n.to_string(), Some(v.to_string())),
            None => (body.to_string(), None),
        };

        let is_bool = match known.get(name.as_str()) {
            Some(b) => *b,
            None => return Err(ConfigError::UnknownFlag(name)),
        };

        match value {
            Some(v) => {
                out.insert(name, v);
            }
            None if is_bool => {
                out.insert(name, "true".to_string());
            }
            None if i + 1 < args.len() => {
                i += 1;
                out.insert(name, args[i].clone());
            }
            None => {
                return Err(ConfigError::Parse(format!("reading flag {name:?}: missing value")))
            }
        }

        i += 1;
    }

    Ok(out)
}

/// Escape a string for the canonical JSON dump.
fn json_escape(s: &str) -> String {
    let mut out = String::with_capacity(s.len() + 2);
    for c in s.chars() {
        match c {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\t' => out.push_str("\\t"),
            '\r' => out.push_str("\\r"),
            c => out.push(c),
        }
    }

    out
}
{{with .Binary}}
/// Config for {{.Name}}.
#[derive(Debug, Clone, PartialEq)]
pub struct {{pascal .Name}}Config {
{{- range .Config}}
    /// {{.Doc}}
    pub {{snake .Name}}: {{rstype .Type}},
{{- end}}
}

impl {{pascal .Name}}Config {
    /// Resolve config from flags then env then defaults.
    pub fn load(args: &[String]) -> Result<Self, ConfigError> {
        let mut known: HashMap<&str, bool> = HashMap::new();
{{- range .Config}}{{if .Flag}}
        known.insert({{quote .Flag}}, {{if eq (rstype .Type) "bool"}}true{{else}}false{{end}});
{{- end}}{{end}}

        let flags = parse_flags(args, &known)?;
{{range .Config}}{{if not .RequiredWhen}}{{template "resolve" .}}{{end}}{{end}}
{{- range .Config}}{{if .RequiredWhen}}{{template "resolve" .}}{{end}}{{end}}

        Ok(Self {
{{- range .Config}}
{{- if eq (printf "%s" .Type) "duration"}}
            {{snake .Name}}: parse_duration_ms(&raw_{{snake .Name}})?,
{{- else if eq (rstype .Type) "i64"}}
            {{snake .Name}}: raw_{{snake .Name}}
                .trim()
                .parse()
                .map_err(|_| ConfigError::Parse(format!("parsing {{.Name}} {:?} as int", raw_{{snake .Name}})))?,
{{- else if eq (rstype .Type) "bool"}}
            {{snake .Name}}: parse_bool(&raw_{{snake .Name}})?,
{{- else}}
            {{snake .Name}}: raw_{{snake .Name}},
{{- end}}
{{- end}}
        })
    }

    /// Render the resolved config in the canonical cross language form.
    pub fn json(&self) -> String {
        let mut pairs: Vec<String> = Vec::new();
{{- range .Config}}
{{- if eq (rstype .Type) "String"}}
        pairs.push(format!("{}:\"{}\"", {{quote (printf "\"%s\"" .Name)}}, json_escape(&self.{{snake .Name}})));
{{- else if eq (rstype .Type) "bool"}}
        pairs.push(format!("{}:{}", {{quote (printf "\"%s\"" .Name)}}, self.{{snake .Name}}));
{{- else}}
        pairs.push(format!("{}:{}", {{quote (printf "\"%s\"" .Name)}}, self.{{snake .Name}}));
{{- end}}
{{- end}}
        pairs.sort();

        // Built by hand rather than with format! so the generator never has to
        // escape braces through a Go template.
        let mut out = String::from("{");
        out.push_str(&pairs.join(","));
        out.push('}');

        out
    }
}
{{end}}
{{- define "resolve"}}
        let raw_{{snake .Name}}: Option<String> = None
{{- if .Flag}}
            .or_else(|| flags.get({{quote .Flag}}).cloned())
{{- end}}
{{- if .Env}}
            .or_else(|| env::var({{quote .Env}}).ok())
{{- end}}
            ;
        let raw_{{snake .Name}} = match raw_{{snake .Name}} {
            Some(v) => v,
{{- if .Required}}
            None => return Err(ConfigError::MissingRequired({{quote .Name}}.to_string())),
{{- else}}
{{- with .RequiredWhen}}
            None if raw_{{snake .Key}} == {{quote .Equals}} => return Err(ConfigError::MissingRequired({{quote (printf "%s when %s is %s" $.Name .Key .Equals)}}.to_string())),
{{- end}}
            None => {{quote .Default}}.to_string(),
{{- end}}
        };
{{- end}}`))
