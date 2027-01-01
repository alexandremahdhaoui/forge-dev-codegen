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

package configgen

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/surface"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

func emitRust(b Binary) (File, error) {
	if err := b.CheckRustNames(); err != nil {
		return File{}, refusal.At(err, "properties")
	}

	view := viewOf(b, "//")
	view["Filled"] = b.holds(func(k Key) bool { return k.Filled })
	view["Arguments"] = b.holds(func(k Key) bool { return len(k.ArgumentOf) > 0 })
	view["ParsedSecrets"] = b.holds(func(k Key) bool { return k.Hidden && k.Type != TypeString && k.Type != TypeEnum })

	return render(rsTmpl, "zz_generated_config.rs", view)
}

func fileKeys(keys []Key) string {
	quoted := []string{}

	for _, key := range keys {
		if key.InFile {
			quoted = append(quoted, Quote(fileEntry(key)))
		}
	}

	return strings.Join(quoted, ", ")
}

func fileEntry(k Key) string {
	return surface.Camel(k.Name)
}

func sources(k Key) string {
	if k.HoldsRecords() {
		return "the config file"
	}

	word := "--" + k.Flag
	if k.Argument {
		word = "the argument " + k.Name
	}

	if k.InFile {
		return word + ", " + k.Env + " or the config file"
	}

	return word + " or " + k.Env
}

func (b Binary) CheckRustNames() error {
	mistakes := []error{}

	for _, key := range b.Config {
		if !rustname.IsFieldName(key.Name) {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("key %q: the name gives no field of a Rust struct", key.Name), key.Name))
		}

		mistakes = append(mistakes, refusal.At(checkFileEntry(key, b.Config), key.Name), refusal.At(checkVariants(key), key.Name, "enum"))
	}

	return errors.Join(mistakes...)
}

func checkVariants(key Key) error {
	variants := map[string]string{}
	mistakes := []error{}

	for i, value := range key.Values {
		variant := rustname.Pascal(value)
		if !rustname.IsPascalIdent(variant) || variant == "Self" {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("key %q: enum value %q gives no Rust variant name", key.Name, value), i))
		}

		if earlier, taken := variants[variant]; taken {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("key %q: enum values %q and %q both give the Rust variant %s", key.Name, earlier, value, variant), i))
		}

		variants[variant] = value
	}

	return errors.Join(mistakes...)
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
	case TypeRecords:
		return "Vec<" + k.Record() + ">"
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
			parts = append(parts, Quote(rest))

			break
		}

		if at[0] > 0 {
			parts = append(parts, Quote(rest[:at[0]]))
		}

		parts = append(parts, rustText(rest[at[2]:at[3]]))
		rest = rest[at[1]:]
	}

	return "[" + strings.Join(parts, ", ") + "].concat()"
}

func rustLongEnough(k Key, text string) string {
	if !k.Secret || len(k.References()) == 0 {
		return text
	}

	return fmt.Sprintf("long_enough(%s, %d).map_err(|cause| ConfigError::Parse(format!(%s)))?", text, k.Shortest, Quote("resolving "+k.Name+": {cause}"))
}

func rustText(key string) string {
	return "value_" + fieldName(key) + ".as_deref().unwrap_or_default()"
}

func rustFallback(k Key) string {
	missing := []string{}
	for _, name := range k.References() {
		missing = append(missing, rustText(name)+".is_empty()")
	}

	if len(missing) == 0 {
		return rustDefault(k)
	}

	return "if " + strings.Join(missing, " || ") + " { String::new() } else { " + rustDefault(k) + " }"
}

func owned(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, Quote(value)+".to_string()")
	}

	return out
}

func rustChoiceHolds(b Binary, when Condition) string {
	choice, _ := find(b.Config, when.Key)
	value := "value_" + fieldName(when.Key)

	if choice.Type == TypeEnum {
		return value + " == Some(" + rustStruct(choice) + "::" + rustname.Pascal(when.Equals) + ")"
	}

	return value + ".as_deref() == Some(" + Quote(when.Equals) + ")"
}

var rsFuncs = template.FuncMap{
	"pascal":  rustname.Pascal,
	"snake":   fieldName,
	"quote":   Quote,
	"sources": sources,
	"entry":   fileEntry,
	"join":    strings.Join,
	"type":    rustType,
	"rawtype": rustRawType,
	"enum":    rustStruct,
	"default": func(k Key) string { return rustLongEnough(k, rustDefault(k)) },
	"text":    rustText,
	"holds":   rustChoiceHolds,
	"field":   rustname.RustIdent,
	"entries": fileKeys,
	"emptied": func(k Key) bool {
		if k.Spare {
			return k.Default == ""
		}

		repeats := k.Type == TypeList || k.Type == TypeMap

		return repeats && !k.Required && k.RequiredWhen == nil && len(k.DefaultList)+len(k.DefaultMap) == 0
	},
	"fallback": func(k Key) string { return rustLongEnough(k, rustFallback(k)) },
	"scope": func(root map[string]any, l Loader, k Key) map[string]any {
		readsFile := slices.ContainsFunc(l.Fields(), func(k Key) bool { return k.InFile })

		return map[string]any{"Root": root, "Key": k, "ReadsFile": readsFile}
	},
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
    Several(Vec<ConfigError>),
}

impl std::fmt::Display for ConfigError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        let text = match self {
            ConfigError::MissingRequired(k) => format!("missing {k}"),
{{- if .Secrets}}
            ConfigError::UnknownFlag(flags) => {
                format!("unknown flag, expected {flags}. The flag is not shown because it may contain a secret")
            }
{{- else}}
            ConfigError::UnknownFlag(k) => format!("checking flag {k:?}"),
{{- end}}
            ConfigError::Parse(m) => m.clone(),
{{- if .File}}
            ConfigError::File(m) => format!("reading config file {m}"),
{{- end}}
            ConfigError::Several(all) => {
                all.iter().map(Self::to_string).collect::<Vec<_>>().join("\n")
            }
        };

        f.write_str(&without_logins(&text))
    }
}

impl std::error::Error for ConfigError {}

fn without_logins(text: &str) -> String {
    let mut shown = String::new();
    let mut rest = text;

    while let Some((before, address)) = rest.split_once("://") {
        let end = address.find([' ', '\t', '\r', '\n']).unwrap_or(address.len());
        let login = address[..end].rfind('@');
        let start = login.unwrap_or(0);
        let query = address[start..end].find(['?', '#']).map_or(end, |at| start + at);

        shown.push_str(before);
        shown.push_str(if login.is_some() { "://***" } else { "://" });
        shown.push_str(&address[start..query]);
        rest = &address[query..];

        if query < end {
            shown.push_str("?***");
            let behind = address[query..end].find(['"', '\'', '\u{60}']);
            rest = &address[behind.map_or(end, |at| query + at)..];
        }
    }

    shown + rest
}
{{- if .Secrets}}

fn long_enough(secret: String, shortest: usize) -> Result<String, String> {
    if (1..shortest).contains(&secret.chars().count()) {
        return Err(format!(
            "the secret is shorter than {shortest} characters, a short text is easy to guess and can stand inside an ordinary word"
        ));
    }

    Ok(secret)
}
{{- end}}
{{- if .ParsedSecrets}}

fn hidden(name: &str, kind: &str) -> ConfigError {
    ConfigError::Parse(format!("parsing {name} hidden as {kind}"))
}
{{- end}}

{{- if .Binary.Config}}

fn gather<T>(
    refused: &mut Vec<ConfigError>,
    read: impl FnOnce() -> Result<Option<T>, ConfigError>,
) -> Option<T> {
    read().unwrap_or_else(|error| {
        refused.push(error);

        None
    })
}

fn together(refused: Vec<ConfigError>) -> ConfigError {
    match <[ConfigError; 1]>::try_from(refused) {
        Ok([only]) => only,
        Err(all) => ConfigError::Several(all),
    }
}

type Flags = HashMap<String, {{if .Repeats}}Vec<String>{{else}}String{{end}}>;

struct Source {
    key: &'static str,
    flag: &'static str,
    variable: &'static str,
{{- if .Arguments}}
    argument: bool,
{{- end}}
}

impl Source {
    fn read(&self, flags: &Flags) -> Result<Option<String>, ConfigError> {
        match flags.get(self.flag){{if .Repeats}}.and_then(|values| values.last()){{end}} {
            Some(text) => Ok(Some(text.clone())),
            None => self.read_variable(flags),
        }
    }

    fn read_variable(&self, flags: &Flags) -> Result<Option<String>, ConfigError> {
        match env::var(self.variable) {
            Ok(text) => Ok(Some(text)),
            Err(env::VarError::NotPresent) => Ok(None),
            Err(env::VarError::NotUnicode(_)) => {
                Err(self.refuse(flags, "the value is not valid UTF-8"))
            }
        }
    }
{{- if .Filled}}

    fn read_filled(&self, flags: &Flags) -> Result<Option<String>, ConfigError> {
        match self.read(flags)? {
            Some(text) if text.is_empty() => Err(self.refuse(flags, "the value is empty")),
            found => Ok(found),
        }
    }
{{- end}}
{{- if .Repeats}}

    fn read_entries(&self, flags: &Flags) -> Result<Option<Vec<String>>, ConfigError> {
        let (entries, place) = match (flags.get(self.flag), self.read_variable(flags)) {
{{- if .Arguments}}
            (Some(values), _) if self.argument => (values.clone(), "among the words"),
{{- end}}
            (Some(values), _) => (values.clone(), "of a repeated flag"),
            (None, Ok(Some(raw))) => (raw.split(',').map(str::to_string).collect(), "between two commas"),
            (None, Ok(None)) => return Ok(None),
            (None, Err(error)) => return Err(error),
        };

        if entries == [""]{{if .Arguments}} && place != "among the words"{{end}} {
            return Ok(Some(Vec::new()));
        }

        if entries.iter().any(String::is_empty) {
{{- if .Secrets}}
            let cause = format!("parsing {} hidden as list: an entry {place} is empty", self.key);
{{- else}}
            let cause = format!("parsing {} {:?}: an entry {place} is empty", self.key, entries.join(","));
{{- end}}

            return Err(self.refuse(flags, cause));
        }

        Ok(Some(entries))
    }
{{- end}}

    fn place(&self, flags: &Flags) -> String {
        if {{if .Arguments}}self.argument && flags.contains_key(self.flag) {
            format!("the argument {}", self.key)
        } else if {{end}}flags.contains_key(self.flag) {
            format!("--{}", self.flag)
        } else {
            self.variable.to_string()
        }
    }

    fn refuse(&self, flags: &Flags, cause: impl std::fmt::Display) -> ConfigError {
        ConfigError::Parse(format!("reading {} from {}: {cause}", self.key, self.place(flags)))
    }
}
{{- end}}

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
            None => {
{{- if .Secrets}}
                let mut flags: Vec<String> = known.keys().map(|flag| format!("--{flag}")).collect();
                flags.sort();

                return Err(ConfigError::UnknownFlag(flags.join(", ")));
{{- else}}
                return Err(ConfigError::UnknownFlag(name));
{{- end}}
            }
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
            c if c < ' ' => out.push_str(&format!("\\u{:04x}", c as u32)),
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
{{- range .Config}}{{if .Values}}{{template "enum" .}}{{else if .HoldsRecords}}{{template "record" .}}{{end}}{{end}}
{{- if $.File}}{{template "file" $}}{{end}}
{{- range .Loaders}}
/// Config for {{.Doc}}.
#[derive({{if not $.Secrets}}Debug, {{end}}Clone, PartialEq)]
pub struct {{pascal .Name}}Config {
{{- range .Fields}}
{{- with .Doc}}
    /// {{.}}
{{- end}}
    pub {{field .Name}}: {{type .}},
{{- end}}
}
{{- if $.Secrets}}

impl std::fmt::Debug for {{pascal .Name}}Config {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("{{pascal .Name}}Config")
{{- range .Fields}}
            .field("{{snake .Name}}", &{{if .Secret}}format_args!("hidden"){{else}}self.{{field .Name}}{{end}})
{{- end}}
            .finish()
    }
}
{{- end}}

impl {{pascal .Name}}Config {
    /// Resolve config from flags then env then {{if $.File}}the config file then {{end}}defaults.
    pub fn load(args: &[String]) -> Result<Self, ConfigError> {
{{- if .Config}}
        let mut known: HashMap<&str, bool> = HashMap::new();
{{- range .Config}}{{if .Flag}}
        known.insert({{quote .Flag}}, {{eq (type .) "bool"}});
{{- end}}{{end}}

        let flags = parse_flags(args, &known)?;
        let mut refused = Vec::new();
{{- else}}
        parse_flags(args, &HashMap::new())?;
{{- end}}
{{$loader := .}}{{range .Resolved}}{{template "resolve" scope $ $loader .}}{{end}}
{{- if .Config}}

        let (
            true,
{{- range .Fields}}
            Some({{field .Name}}),
{{- end}}
        ) = (
            refused.is_empty(),
{{- range .Fields}}
            value_{{snake .Name}},
{{- end}}
        ) else {
            return Err(together(refused));
        };
{{- end}}

        Ok(Self {
{{- range .Fields}}
            {{field .Name}},
{{- end}}
        })
    }

    /// Render the resolved config in the canonical cross language form.
    pub fn json(&self) -> String {
        let mut pairs: [String; {{len .Fields}}] = [
{{- range .Fields}}
{{- if .Secret}}
            {{quote (printf "\"%s\":\"hidden\"" .Name)}}.to_string(),
{{- else if eq .Type "string"}}
            format!("{}:\"{}\"", {{quote (printf "\"%s\"" .Name)}}, json_escape(&self.{{field .Name}})),
{{- else if eq .Type "enum"}}
            format!("{}:\"{}\"", {{quote (printf "\"%s\"" .Name)}}, json_escape(self.{{field .Name}}.as_str())),
{{- else if eq .Type "list"}}
            format!("{}:{}", {{quote (printf "\"%s\"" .Name)}}, json_list(&self.{{field .Name}})),
{{- else if eq .Type "map"}}
            format!("{}:{}", {{quote (printf "\"%s\"" .Name)}}, json_map(&self.{{field .Name}})),
{{- else if .HoldsRecords}}
            format!("{}:[{}]", {{quote (printf "\"%s\"" .Name)}}, self.{{field .Name}}.iter().map({{.Record}}::json).collect::<Vec<_>>().join(",")),
{{- else}}
            format!("{}:{}", {{quote (printf "\"%s\"" .Name)}}, self.{{field .Name}}),
{{- end}}
{{- end}}
        ];
        pairs.sort();

        // Built by hand rather than with format! so the generator never has to
        // escape braces through a Go template.
        let mut out = String::from("{");
        out.push_str(&pairs.join(","));
        out.push('}');

        out
    }
}
{{end}}{{end}}
{{- define "hide"}}{{if .Hidden}}.map_err(|_| hidden({{quote .Name}}, "{{.Type}}")){{end}}{{end}}
{{- define "refuse"}}.map_err(|{{if .Hidden}}_{{else}}error{{end}}| from.refuse(&flags, {{if .Hidden}}hidden({{quote .Name}}, "{{.Type}}"){{else}}error{{end}})){{end}}
{{- define "parsed"}}
{{- if eq .Type "duration"}}parse_duration_ms(&raw).map(Some){{template "refuse" .}}
{{- else if eq .Type "int"}}raw.trim()
                .parse::<i64>()
                .map(Some)
                .map_err(|_| from.refuse(&flags, {{if .Hidden}}hidden({{quote .Name}}, "int"){{else}}format!("parsing {{.Name}} {raw:?} as int"){{end}}))
{{- else if eq .Type "bool"}}parse_bool(&raw).map(Some){{template "refuse" .}}
{{- else if eq .Type "enum"}}{{enum .}}::parse(&raw).map(Some).map_err(|error| from.refuse(&flags, error))
{{- else}}Ok(Some(raw))
{{- end}}
{{- end}}
{{- define "entries"}}from.read_entries(&flags)?
{{- if eq .Type "map"}}
                .map(|entries| parse_map({{quote .Name}}, entries))
                .transpose(){{template "refuse" .}}?
{{- end}}
{{- end}}
{{- define "text"}}from.read{{if and .Filled (or .ConfigFile (not .Spare))}}_filled{{end}}(&flags)?
{{- if .Secret}}
                .map(|text| long_enough(text, {{.Shortest}}))
                .transpose()
                .map_err(|cause| from.refuse(&flags, cause))?
{{- end}}
{{- end}}
{{- define "unknown"}}
{{- if .Needs}}
                None if {{range $i, $name := .Needs}}{{if $i}} || {{end}}value_{{snake $name}}.is_none(){{end}} => return Ok(None),
{{- end}}
{{- end}}
{{- define "resolve"}}
{{- $root := .Root}}
{{- with .Key}}
{{- if .HoldsRecords}}
{{- if .Spare}}
{{- else if .Required}}
        let value_{{snake .Name}} = gather(&mut refused, || {
            file.{{field .Name}}.clone().map(Some).ok_or_else(|| ConfigError::MissingRequired({{quote (printf "%s: set it with %s" .Name (sources .))}}.to_string()))
        });
{{- else}}
        let value_{{snake .Name}} = Some(file.{{field .Name}}.clone().unwrap_or_default());
{{- end}}
{{- else}}
{{- $checksOnly := and .Spare (not .LocatesFile)}}
{{- $entries := or (eq .Type "list") (eq .Type "map")}}
        {{if not $checksOnly}}let value_{{snake .Name}} = {{end}}gather(&mut refused, || {
            let from = Source {
                key: {{quote .Name}},
                flag: {{quote .Flag}},
                variable: {{quote .Env}},
{{- if $root.Arguments}}
                argument: {{.Argument}},
{{- end}}
            };
{{- if $checksOnly}}
{{- if $entries}}
            {{template "entries" .}};
{{- else if eq .Type "string"}}
            {{template "text" .}};
{{- else}}
            if let Some(raw) = {{template "text" .}} {
                {{template "parsed" .}}?;
            }
{{- end}}

            Ok(Some(()))
        });
{{- else}}
            let raw{{if $entries}} = {{template "entries" .}}{{else}}: Option<String> = {{template "text" .}}{{end}}
{{- if .InFile}}
                .or_else(|| file.{{field .Name}}.clone())
{{- end}};
{{- if .ConfigFile}}
            let named = raw.is_some();
{{- if .Hidden}}
            let place = if named {
                format!("from {}", from.place(&flags))
            } else {
                {{quote .Default}}.to_string()
            };
{{- end}}
{{- end}}
{{- if emptied .}}
            let raw = raw.unwrap_or_default();
{{- else if .Spare}}
            let raw = match raw {
                Some(v) => v,
{{- template "unknown" .}}
                None => {{fallback .}},
            };
{{- else}}
            let raw = match raw {
{{- if .Secret}}
{{- with .RequiredWhen}}
                Some(v) if v.is_empty() && {{holds $root.Binary .}} => return Err(ConfigError::Parse({{quote (printf "resolving %s when %s is %s: the secret is empty" $.Key.Name .Key .Equals)}}.to_string())),
{{- end}}
{{- end}}
                Some(v) => v,
{{- if .Required}}
                None => return Err(ConfigError::MissingRequired({{quote (printf "%s: set it with %s" .Name (sources .))}}.to_string())),
{{- else}}
{{- with .RequiredWhen}}
                None if {{holds $root.Binary .}} => return Err(ConfigError::MissingRequired({{quote (printf "%s when %s is %s: set it with %s" $.Key.Name .Key .Equals (sources $.Key))}}.to_string())),
{{- end}}
{{- template "unknown" .}}
{{- range .Lacks}}
                None if {{text .Name}}.is_empty() => return Err(ConfigError::MissingRequired({{quote (printf "%s: its default needs %s, set %s with %s, or set %s with %s" $.Key.Name .Name $.Key.Name (sources $.Key) .Name (sources .))}}.to_string())),
{{- end}}
                None => {{default .}},
{{- end}}
            };
{{- end}}

            {{if .ConfigFile}}Ok(Some((raw, named{{if .Hidden}}, place{{end}}))){{else}}{{template "parsed" .}}{{end}}
        });
{{- if .ConfigFile}}

        let Some((path, named{{if .Hidden}}, place{{end}})) = value_{{snake .Name}} else {
            return Err(together(refused));
        };

        let Some({{if $.ReadsFile}}file{{else}}_{{end}}) = gather(&mut refused, || {
            {{pascal $root.Binary.Name}}File::read(&path, named{{if .Hidden}}, &place{{end}}).map(Some)
        }) else {
            return Err(together(refused));
        };
{{- if not .Spare}}
        let value_{{snake .Name}} = Some(path);
{{- end}}
{{end}}
{{- end}}
{{- end}}
{{- end}}
{{- end}}
{{- define "record"}}
#[derive(Debug, Clone, PartialEq, serde::Deserialize)]
#[serde(deny_unknown_fields)]
pub struct {{.Record}} {
{{- $list := .}}
{{- range .Fields}}
{{- if $list.IsOptional .}}
    #[serde(rename = {{quote .}}, default, deserialize_with = "present")]
    pub {{field .}}: Option<String>,
{{- else}}
    #[serde(rename = {{quote .}})]
    pub {{field .}}: String,
{{- end}}
{{- end}}
}

impl {{.Record}} {
    fn json(&self) -> String {
        let pairs = [
{{- range .Fields}}
            {{if $list.IsOptional .}}self.{{field .}}.as_ref(){{else}}Some(&self.{{field .}}){{end}}
                .map(|text| format!("{}:\"{}\"", {{quote (printf "\"%s\"" .)}}, json_escape(text))),
{{- end}}
        ];
        let written: Vec<String> = pairs.into_iter().flatten().collect();

        ["{", &written.join(","), "}"].concat()
    }
}
{{end}}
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
                    "parsing {{.Name}} {{if .Hidden}}hidden{{else}}{raw:?}{{end}}: the values are {}",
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
    #[serde(rename = {{quote (entry .)}}, deserialize_with = "present")]
    {{field .Name}}: Option<{{rawtype .}}>,
{{- end}}{{end}}
}

{{- $strings := false}}{{range .InFile}}{{if .HoldsStrings}}{{$strings = true}}{{end}}{{end}}
{{- if $strings}}

#[derive(Default, serde::Deserialize)]
#[serde(default)]
struct {{pascal .Binary.Name}}FileStrings {
{{- range .InFile}}{{if .HoldsStrings}}
    #[serde(rename = {{quote (entry .)}}, deserialize_with = "present")]
    {{field .Name}}: Option<{{rawtype .}}>,
{{- end}}{{end}}
}
{{end}}
impl {{pascal .Binary.Name}}File {
    #[allow(clippy::disallowed_methods)]
    fn text_of(path: &str) -> std::io::Result<String> {
        static PIPES: std::sync::Mutex<std::collections::BTreeMap<String, String>> =
            std::sync::Mutex::new(std::collections::BTreeMap::new());

        if std::fs::metadata(path).map_or(true, |found| found.is_file()) {
            return std::fs::read_to_string(path);
        }

        let mut pipes = PIPES.lock().unwrap_or_else(std::sync::PoisonError::into_inner);

        if let Some(text) = pipes.get(path) {
            return Ok(text.clone());
        }

        let text = std::fs::read_to_string(path)?;
        pipes.insert(path.to_string(), text.clone());

        Ok(text)
    }

    #[allow(clippy::disallowed_methods, clippy::single_element_loop)]
    fn read(path: &str, named: bool{{if .Secrets}}, place: &str{{end}}) -> Result<Self, ConfigError> {
        if path.is_empty() {
            return Ok(Self::default());
        }

        let refuse = |cause: String| {
            ConfigError::File(format!("{{if .Secrets}}{place}{{else}}{path:?}{{end}}: {cause}"))
        };

        let text = match Self::text_of(path) {
            Ok(text) => text,
            Err(error) if error.kind() == std::io::ErrorKind::NotFound && !named => {
                return Ok(Self::default())
            }
            Err(error) => return Err(refuse(error.to_string())),
        };

        let refuse_text = |error: serde_saphyr::Error| {
            let place = error.location().map_or_else(String::new, |at| {
                format!("line {} column {}: ", at.line(), at.column())
            });
{{- if .Secrets}}

            refuse(format!(
                "{place}the text is not shown because the file may contain {}",
                [{{entries .Secrets}}].join(", ")
            ))
{{- else}}

            let cause = match &error {
                serde_saphyr::Error::NullIntoString { .. } => "the value is missing".to_string(),
                serde_saphyr::Error::QuotingRequired { value, .. } => {
                    format!("expected a string but found {value}, add quotes: \"{value}\"")
                }
                _ => serde_saphyr::MessageFormatter::format_message(
                    &serde_saphyr::UserMessageFormatter,
                    &error,
                )
                .into_owned(),
            };

            refuse(format!("{place}{cause}"))
{{- end}}
        };

        let options = serde_saphyr::options! { with_snippet: false };
        let entries: HashMap<{{if .Secrets}}serde_saphyr::Spanned<String>{{else}}String{{end}}, serde::de::IgnoredAny> =
            serde_saphyr::from_str_with_options(&text, options.clone()).map_err(refuse_text)?;

        for (name, sources) in [
{{- range .Binary.Config}}{{if not .InFile}}
            ({{quote (entry .)}}, {{quote (sources .)}}),
{{- end}}{{end}}
        ] {
            if {{if .Secrets}}entries.keys().any(|entry| entry.value == name){{else}}entries.contains_key(name){{end}} {
                return Err(refuse(format!(
                    "entry {name:?}: the path of this file depends on it, set it with {sources}"
                )));
            }
        }

{{- if .Secrets}}

        let known = [{{entries .Binary.Config}}];

        let unknown = entries.keys().filter(|entry| !known.contains(&entry.value.as_str()));

        if let Some((line, column)) = unknown.map(|entry| (entry.referenced.line(), entry.referenced.column())).min() {
            return Err(refuse(format!(
                "line {line} column {column}: unknown entry, expected {}. The entry is not shown because the file may contain {}",
                known.join(", "),
                [{{entries .Secrets}}].join(", ")
            )));
        }
{{- end}}

        let file: Self =
            serde_saphyr::from_str_with_options(&text, options).map_err(refuse_text)?;
{{- if $strings}}

        let options = serde_saphyr::options! { with_snippet: false, no_schema: true };
        let _: {{pascal .Binary.Name}}FileStrings =
            serde_saphyr::from_str_with_options(&text, options).map_err(refuse_text)?;
{{- end}}
{{range .Binary.Config}}{{if .InFile}}
{{- if .Filled}}
        if file.{{field .Name}}.as_ref().is_some_and(String::is_empty) {
            return Err(refuse("entry \"{{entry .}}\": the value is empty".to_string()));
        }
{{end}}
{{- if .Secret}}
        if let Some(text) = &file.{{field .Name}} {
            long_enough(text.clone(), {{.Shortest}})
                .map_err(|cause| refuse(format!("entry \"{{entry .}}\": {cause}")))?;
        }
{{end}}
{{- if and .Hidden (eq .Type "int")}}
        if let Some(raw) = &file.{{field .Name}} {
            raw.trim()
                .parse::<i64>()
                .map_err(|_| refuse(format!("entry \"{{entry .}}\": {}", hidden({{quote .Name}}, "int"))))?;
        }
{{else if eq .Type "int"}}
        if let Some(raw) = &file.{{field .Name}} {
            raw.trim()
                .parse::<i64>()
                .map_err(|_| refuse(format!("entry \"{{entry .}}\": parsing {raw:?} as int")))?;
        }
{{else if or (eq .Type "bool") (eq .Type "duration") (eq .Type "enum")}}
        if let Some(raw) = &file.{{field .Name}} {
            {{if eq .Type "bool"}}parse_bool(raw){{template "hide" .}}{{else if eq .Type "duration"}}parse_duration_ms(raw){{template "hide" .}}{{else}}{{enum .}}::parse(raw){{end}}
                .map_err(|error| refuse(format!("entry \"{{entry .}}\": {error}")))?;
        }
{{end}}
{{- end}}{{end}}
        Ok(file)
    }
}
{{end}}`))
