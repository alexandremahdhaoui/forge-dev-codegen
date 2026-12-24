package configgen

import (
	"fmt"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

func emitRust(b Binary) (File, error) {
	if err := checkVariants(b); err != nil {
		return File{}, err
	}

	holds := func(is func(Key) bool) bool { return slices.ContainsFunc(b.Config, is) }

	return render(rsTmpl, "zz_generated_config.rs", map[string]any{
		"Header":  header("//"),
		"Binary":  b,
		"File":    holds(func(k Key) bool { return k.ConfigFile }),
		"Repeats": holds(func(k Key) bool { return k.Type == TypeList || k.Type == TypeMap }),
		"Lists":   holds(func(k Key) bool { return k.Type == TypeList }),
		"Maps":    holds(func(k Key) bool { return k.Type == TypeMap }),
		"Secrets": holds(func(k Key) bool { return k.Secret }),
	})
}

func checkVariants(b Binary) error {
	for _, key := range b.Config {
		variants := map[string]string{}

		for _, value := range key.Values {
			variant := rustname.Pascal(value)
			if !rustname.IsPascalIdent(variant) || variant == "Self" {
				return fmt.Errorf("key %q: enum value %q gives no Rust variant name", key.Name, value)
			}

			if earlier, taken := variants[variant]; taken {
				return fmt.Errorf("key %q: enum values %q and %q both give the Rust variant %s", key.Name, earlier, value, variant)
			}

			variants[variant] = value
		}
	}

	return nil
}

func rustStruct(k Key) string {
	return rustname.Pascal(k.Name) + "Choice"
}

func rustType(k Key) string {
	switch k.Type {
	case TypeInt, TypeDuration:
		return "i64"
	case TypeBool:
		return "bool"
	case TypeEnum:
		return rustStruct(k)
	default:
		return rustRawType(k)
	}
}

func rustRawType(k Key) string {
	switch k.Type {
	case TypeList:
		return "Vec<String>"
	case TypeMap:
		return "BTreeMap<String, String>"
	default:
		return "String"
	}
}

func rustDefault(k Key) string {
	switch k.Type {
	case TypeList:
		return "vec![" + strings.Join(owned(k.DefaultList...), ", ") + "]"
	case TypeMap:
		entries := []string{}
		for _, name := range sortedNames(k.DefaultMap) {
			entries = append(entries, "("+strings.Join(owned(name, k.DefaultMap[name]), ", ")+")")
		}

		return "BTreeMap::from([" + strings.Join(entries, ", ") + "])"
	}

	if len(k.References()) == 0 {
		return owned(k.Default)[0]
	}

	parts, rest := []string{}, k.Default

	for rest != "" {
		at := reference.FindStringSubmatchIndex(rest)
		if at == nil {
			parts = append(parts, quote(rest))

			break
		}

		if at[0] > 0 {
			parts = append(parts, quote(rest[:at[0]]))
		}

		parts = append(parts, "raw_"+fieldName(rest[at[2]:at[3]])+".as_str()")
		rest = rest[at[1]:]
	}

	return "[" + strings.Join(parts, ", ") + "].concat()"
}

func owned(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, quote(value)+".to_string()")
	}

	return out
}

func rustChoiceHolds(b Binary, when Condition) string {
	choice, _ := find(b.Config, when.Key)
	raw := "raw_" + fieldName(when.Key)

	if choice.Type == TypeEnum {
		return raw + ".eq_ignore_ascii_case(" + quote(when.Equals) + ")"
	}

	return raw + " == " + quote(when.Equals)
}

var rsFuncs = template.FuncMap{
	"pascal":  rustname.Pascal,
	"snake":   fieldName,
	"quote":   quote,
	"join":    strings.Join,
	"type":    rustType,
	"rawtype": rustRawType,
	"enum":    rustStruct,
	"default": rustDefault,
	"holds":   rustChoiceHolds,
	"scope":   func(root map[string]any, k Key) map[string]any { return map[string]any{"Root": root, "Key": k} },
}

var rsTmpl = template.Must(template.New("rs").Funcs(rsFuncs).Parse(`{{.Header}}
//! Config loaders generated from spec.yaml.
//!
//! Precedence is flag then env then {{if .File}}config file then {{end}}default. Durations are integer milliseconds.

#![allow(dead_code)]

use std::collections::{{if .Maps}}{BTreeMap, HashMap}{{else}}HashMap{{end}};
{{- if .Binary.Config}}
use std::env;
{{- end}}

/// Errors config loading can produce.
#[derive(Debug)]
pub enum ConfigError {
    MissingRequired(String),
    UnknownFlag(String),
    Parse(String),
{{- if .File}}
    File(String),
{{- end}}
}

impl std::fmt::Display for ConfigError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            ConfigError::MissingRequired(k) => write!(f, "resolving {k}"),
            ConfigError::UnknownFlag(k) => write!(f, "checking flag {k:?}"),
            ConfigError::Parse(m) => write!(f, "{m}"),
{{- if .File}}
            ConfigError::File(m) => write!(f, "reading config file {m}"),
{{- end}}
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
) -> Result<HashMap<String, {{if .Repeats}}Vec<String>{{else}}String{{end}}>, ConfigError> {
    let mut out{{if .Repeats}}: HashMap<String, Vec<String>>{{end}} = HashMap::new();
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
                out.{{if .Repeats}}entry(name).or_default().push(v){{else}}insert(name, v){{end}};
            }
            None if is_bool => {
                out.{{if .Repeats}}entry(name).or_default().push("true".to_string()){{else}}insert(name, "true".to_string()){{end}};
            }
            None if i + 1 < args.len() => {
                i += 1;
                out.{{if .Repeats}}entry(name).or_default().push(args[i].clone()){{else}}insert(name, args[i].clone()){{end}};
            }
            None => {
                return Err(ConfigError::Parse(format!("reading flag {name:?}: missing value")))
            }
        }

        i += 1;
    }

    Ok(out)
}
{{- if .Repeats}}

fn read_entries(
    name: &str,
    flag: Option<&Vec<String>>,
    variable: &str,
) -> Result<Option<Vec<String>>, ConfigError> {
    if let Some(values) = flag {
        return Ok(Some(values.clone()));
    }

    let Ok(raw) = env::var(variable) else {
        return Ok(None);
    };

    if raw.is_empty() {
        return Ok(Some(Vec::new()));
    }

    let entries: Vec<String> = raw.split(',').map(str::to_string).collect();

    if entries.iter().any(String::is_empty) {
        return Err(ConfigError::Parse(format!(
            "parsing {name} {raw:?}: an entry between two commas is empty"
        )));
    }

    Ok(Some(entries))
}
{{- end}}
{{- if .Maps}}

fn parse_map(name: &str, entries: Vec<String>) -> Result<BTreeMap<String, String>, ConfigError> {
    let mut out = BTreeMap::new();

    for entry in entries {
        let Some((key, value)) = entry.split_once('=') else {
            return Err(ConfigError::Parse(format!(
                "parsing {name} {entry:?}: an entry is written as name=value"
            )));
        };

        if out.insert(key.to_string(), value.to_string()).is_some() {
            return Err(ConfigError::Parse(format!(
                "parsing {name} {entry:?}: the name {key:?} appears twice"
            )));
        }
    }

    Ok(out)
}
{{- end}}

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
{{- if .Repeats}}

fn json_string(s: &str) -> String {
    format!("\"{}\"", json_escape(s))
}
{{- end}}
{{- if .Lists}}

fn json_list(values: &[String]) -> String {
    let items: Vec<String> = values.iter().map(|value| json_string(value)).collect();

    ["[", &items.join(","), "]"].concat()
}
{{- end}}
{{- if .Maps}}

fn json_map(values: &BTreeMap<String, String>) -> String {
    let items: Vec<String> = values
        .iter()
        .map(|(name, value)| [json_string(name), json_string(value)].join(":"))
        .collect();

    ["{", &items.join(","), "}"].concat()
}
{{- end}}
{{- if .File}}

fn present<'de, D, T>(deserializer: D) -> Result<Option<T>, D::Error>
where
    D: serde::Deserializer<'de>,
    T: serde::Deserialize<'de>,
{
    T::deserialize(deserializer).map(Some)
}
{{- end}}
{{with .Binary}}
{{- range .Config}}{{if .Values}}{{template "enum" .}}{{end}}{{end}}
{{- if $.File}}{{template "file" $}}{{end}}
/// Config for {{.Name}}.
#[derive(Debug, Clone, PartialEq)]
pub struct {{pascal .Name}}Config {
{{- range .Config}}
{{- with .Doc}}
    /// {{.}}
{{- end}}
    pub {{snake .Name}}: {{type .}},
{{- end}}
}

impl {{pascal .Name}}Config {
    /// Resolve config from flags then env then {{if $.File}}the config file then {{end}}defaults.
    pub fn load(args: &[String]) -> Result<Self, ConfigError> {
{{- if .Config}}
        let mut known: HashMap<&str, bool> = HashMap::new();
{{- range .Config}}
        known.insert({{quote .Flag}}, {{eq (type .) "bool"}});
{{- end}}

        let flags = parse_flags(args, &known)?;
{{- else}}
        parse_flags(args, &HashMap::new())?;
{{- end}}
{{range .Resolved}}{{template "resolve" scope $ .}}{{end}}

        Ok(Self {
{{- range .Config}}
{{- if eq .Type "duration"}}
            {{snake .Name}}: parse_duration_ms(&raw_{{snake .Name}})?,
{{- else if eq .Type "int"}}
            {{snake .Name}}: raw_{{snake .Name}}
                .trim()
                .parse()
                .map_err(|_| ConfigError::Parse(format!("parsing {{.Name}} {:?} as int", raw_{{snake .Name}})))?,
{{- else if eq .Type "bool"}}
            {{snake .Name}}: parse_bool(&raw_{{snake .Name}})?,
{{- else if eq .Type "enum"}}
            {{snake .Name}}: {{enum .}}::parse(&raw_{{snake .Name}})?,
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
{{- if eq .Type "string"}}
        pairs.push(format!("{}:\"{}\"", {{quote (printf "\"%s\"" .Name)}}, json_escape(&self.{{snake .Name}})));
{{- else if eq .Type "enum"}}
        pairs.push(format!("{}:\"{}\"", {{quote (printf "\"%s\"" .Name)}}, json_escape(self.{{snake .Name}}.as_str())));
{{- else if eq .Type "list"}}
        pairs.push(format!("{}:{}", {{quote (printf "\"%s\"" .Name)}}, json_list(&self.{{snake .Name}})));
{{- else if eq .Type "map"}}
        pairs.push(format!("{}:{}", {{quote (printf "\"%s\"" .Name)}}, json_map(&self.{{snake .Name}})));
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
{{- $root := .Root}}
{{- with .Key}}
{{- if or (eq .Type "list") (eq .Type "map")}}
        let raw_{{snake .Name}} = read_entries({{quote .Name}}, flags.get({{quote .Flag}}), {{quote .Env}})?
{{- if eq .Type "map"}}
            .map(|entries| parse_map({{quote .Name}}, entries))
            .transpose()?
{{- end}}
{{- if .InFile}}
            .or_else(|| file.{{snake .Name}}.clone())
{{- end}};
{{- else}}
        let raw_{{snake .Name}}: Option<String> = None
            .or_else(|| flags.get({{quote .Flag}}){{if $root.Repeats}}.and_then(|values| values.last()){{end}}.cloned())
            .or_else(|| env::var({{quote .Env}}).ok())
{{- if .InFile}}
            .or_else(|| file.{{snake .Name}}.clone())
{{- end}}
            ;
{{- end}}
{{- if .ConfigFile}}
        let named = raw_{{snake .Name}}.is_some();
{{- end}}
        let raw_{{snake .Name}} = match raw_{{snake .Name}} {
{{- if .Secret}}
{{- if .Required}}
            Some(v) if v.is_empty() => return Err(ConfigError::Parse({{quote (printf "resolving %s: the secret is empty" .Name)}}.to_string())),
{{- end}}
{{- with .RequiredWhen}}
            Some(v) if v.is_empty() && {{holds $root.Binary .}} => return Err(ConfigError::Parse({{quote (printf "resolving %s when %s is %s: the secret is empty" $.Key.Name .Key .Equals)}}.to_string())),
{{- end}}
{{- end}}
            Some(v) => v,
{{- if .Required}}
            None => return Err(ConfigError::MissingRequired({{quote .Name}}.to_string())),
{{- else}}
{{- with .RequiredWhen}}
            None if {{holds $root.Binary .}} => return Err(ConfigError::MissingRequired({{quote (printf "%s when %s is %s" $.Key.Name .Key .Equals)}}.to_string())),
{{- end}}
            None => {{default .}},
{{- end}}
        };
{{- if .ConfigFile}}
        let file = {{pascal $root.Binary.Name}}File::read(&raw_{{snake .Name}}, named)?;
{{- end}}
{{- end}}
{{- end}}
{{- define "enum"}}
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum {{enum .}} {
{{- range .Values}}
    {{pascal .}},
{{- end}}
}

impl {{enum .}} {
    pub fn as_str(&self) -> &'static str {
        match self {
{{- range .Values}}
            Self::{{pascal .}} => {{quote .}},
{{- end}}
        }
    }

    fn parse(raw: &str) -> Result<Self, ConfigError> {
        [{{range $i, $v := .Values}}{{if $i}}, {{end}}Self::{{pascal $v}}{{end}}]
            .into_iter()
            .find(|value| value.as_str().eq_ignore_ascii_case(raw))
            .ok_or_else(|| {
                ConfigError::Parse(format!(
                    "parsing {{.Name}} {raw:?}: the values are {}",
                    {{quote (join .Values ", ")}}
                ))
            })
    }
}
{{end}}
{{- define "file"}}
#[derive(Default, serde::Deserialize)]
#[serde(default, deny_unknown_fields)]
struct {{pascal .Binary.Name}}File {
{{- range .Binary.Config}}{{if .InFile}}
    #[serde(rename = {{quote .Name}}, deserialize_with = "present")]
    {{snake .Name}}: Option<{{rawtype .}}>,
{{- end}}{{end}}
}

impl {{pascal .Binary.Name}}File {
    #[allow(clippy::disallowed_methods)]
    fn read(path: &str, named: bool) -> Result<Self, ConfigError> {
        if path.is_empty() {
            return Ok(Self::default());
        }

        let refuse = |cause: String| {
            ConfigError::File(format!("{path:?}: {}", cause.trim_start_matches("error: ")))
        };

        let text = match std::fs::read_to_string(path) {
            Ok(text) => text,
            Err(error) if error.kind() == std::io::ErrorKind::NotFound && !named => {
                return Ok(Self::default())
            }
            Err(error) => return Err(refuse(error.to_string())),
        };

        let options = serde_saphyr::options! { with_snippet: {{not .Secrets}} };
        let entries: HashMap<String, serde::de::IgnoredAny> =
            serde_saphyr::from_str_with_options(&text, options.clone())
                .map_err(|error| refuse(error.to_string()))?;

        for (name, sources) in [
{{- range .Binary.Config}}{{if not .InFile}}
            ({{quote .Name}}, {{quote (printf "--%s or %s" .Flag .Env)}}),
{{- end}}{{end}}
        ] {
            if entries.contains_key(name) {
                return Err(refuse(format!(
                    "entry {name:?}: the path of this file depends on it, set it with {sources}"
                )));
            }
        }

        let file: Self = serde_saphyr::from_str_with_options(&text, options)
            .map_err(|error| refuse(error.to_string()))?;
{{range .Binary.Config}}{{if .InFile}}
{{- if eq .Type "int"}}
        if let Some(raw) = &file.{{snake .Name}} {
            raw.trim()
                .parse::<i64>()
                .map_err(|_| refuse(format!("entry \"{{.Name}}\": parsing {raw:?} as int")))?;
        }
{{else if or (eq .Type "bool") (eq .Type "duration") (eq .Type "enum")}}
        if let Some(raw) = &file.{{snake .Name}} {
            {{if eq .Type "bool"}}parse_bool{{else if eq .Type "duration"}}parse_duration_ms{{else}}{{enum .}}::parse{{end}}(raw)
                .map_err(|error| refuse(format!("entry \"{{.Name}}\": {error}")))?;
        }
{{end}}
{{- end}}{{end}}
        Ok(file)
    }
}
{{end}}`))
