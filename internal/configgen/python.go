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
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

func emitPython(b Binary) (File, error) {
	if err := refuseCommands(LangPython, b); err != nil {
		return File{}, err
	}

	view := viewOf(b, "#")
	view["Places"] = b.namesPlaces() || b.holds(Key.IsParsed)

	return render(pyTmpl, "zz_generated_config.py", view)
}

func pyDefault(k Key) string {
	switch k.Type {
	case TypeList:
		return "[" + quoted(k.DefaultList, ", ") + "]"
	case TypeMap:
		entries := []string{}
		for _, name := range sortedNames(k.DefaultMap) {
			entries = append(entries, Quote(name)+": "+Quote(k.DefaultMap[name]))
		}

		return "{" + strings.Join(entries, ", ") + "}"
	}

	parts := []string{}

	for _, part := range k.DefaultParts() {
		if part.Key != "" {
			parts = append(parts, "str(values["+Quote(part.Key)+"])")

			continue
		}

		parts = append(parts, Quote(part.Text))
	}

	return strings.Join(parts, " + ")
}

var pyFuncs = template.FuncMap{
	"pascal":  rustname.Pascal,
	"snake":   fieldName,
	"quote":   Quote,
	"quoted":  quoted,
	"entry":   fileEntry,
	"sources": sources,
	"names":   fileNames,
	"default": pyDefault,
	"holds": func(k Key) string {
		return "values[" + Quote(k.RequiredWhen.Key) + "] == " + Quote(k.RequiredWhen.Equals)
	},
	"fieldtype": func(k Key) string {
		switch k.Type {
		case TypeEnum:
			return "Literal[" + quoted(k.Values, ", ") + "]"
		case TypeList:
			return "list[str]"
		case TypeMap:
			return "dict[str, str]"
		case TypeRecords:
			return "list[dict[str, str]]"
		case TypeInt, TypeDuration:
			return "int"
		case TypeBool:
			return "bool"
		default:
			return "str"
		}
	},
	"pytype": func(t Type) string {
		switch t {
		case TypeInt, TypeDuration:
			return "int"
		case TypeBool:
			return "bool"
		default:
			return "str"
		}
	},
}

var pyTmpl = template.Must(template.New("py").Funcs(pyFuncs).Parse(`{{.Header}}
"""Config loaders generated from spec.yaml.

Precedence is flag then env then {{if .File}}config file then {{end}}default. Durations are integer milliseconds.
"""

from __future__ import annotations

import json
import os
import re
{{- if .Binary.Config}}
from collections.abc import Iterator
from contextlib import contextmanager
{{- end}}
from dataclasses import dataclass
{{- if and .File .Choices}}
from typing import Any, Literal
{{- else if .File}}
from typing import Any
{{- else if .Choices}}
from typing import Literal
{{- end}}
{{- if .File}}

import yaml
{{- end}}


_LOGIN = re.compile(r"://[^ \t\r\n]*@")
_QUERY = re.compile(r"(://[^ \t\r\n?#]*)[?#][^ \t\r\n\"'\x60]*")


class ConfigError(Exception):
    """Raised when config cannot be resolved."""

    def __init__(self, text: str) -> None:
        super().__init__(_QUERY.sub(r"\1?***", _LOGIN.sub("://***@", text)))


class MissingRequiredError(ConfigError):
    """Raised when a required key has no value."""


class UnknownFlagError(ConfigError):
    """Raised when argv holds a flag the spec does not declare."""
{{- if .Binary.Config}}


class _UnknownDefault(Exception):
    """Raised when a default names a refused value."""


@contextmanager
def _gather(refused: list[ConfigError]) -> Iterator[None]:
    try:
        yield
    except _UnknownDefault:
        pass
    except ConfigError as error:
        refused.append(error)


def _together(refused: list[ConfigError]) -> ConfigError:
    return refused[0] if len(refused) == 1 else ConfigError("\n".join(map(str, refused)))
{{- end}}


_DURATION = re.compile(r"^(\d+(?:\.\d+)?)(ns|us|ms|s|m|h)$")

_UNIT_MS = {
    "ns": 1e-6,
    "us": 1e-3,
    "ms": 1.0,
    "s": 1000.0,
    "m": 60000.0,
    "h": 3600000.0,
}


def _parse_duration_ms(raw: str) -> int:
    """Parse a Go style duration into whole milliseconds."""
    m = _DURATION.match(raw.strip())
    if m is None:
        raise ConfigError(f"parsing duration {raw!r}")

    return int(float(m.group(1)) * _UNIT_MS[m.group(2)])


def _parse_bool(raw: str) -> bool:
    """Accept the same spellings as Go strconv.ParseBool."""
    low = raw.strip().lower()
    if low in ("1", "t", "true"):
        return True
    if low in ("0", "f", "false"):
        return False

    raise ConfigError(f"parsing bool {raw!r}")


def _parse_flags(args: list[str], known: dict[str, bool]) -> dict[str, {{if .Repeats}}list[str]{{else}}str{{end}}]:
    """Read --key=value and --key value and bare --flag for bools."""
    out: dict[str, {{if .Repeats}}list[str]{{else}}str{{end}}] = {}
    i = 0
    while i < len(args):
        a = args[i]
        if not a.startswith("--"):
            i += 1
            continue

        a = a[2:]
        name, sep, value = a.partition("=")
        if name not in known:
{{- if .Secrets}}
            flags = ", ".join(sorted(f"--{flag}" for flag in known))
            raise UnknownFlagError(f"unknown flag, expected {flags}. The flag is not shown because it may contain a secret")
{{- else}}
            raise UnknownFlagError(f"checking flag {name!r}")
{{- end}}

        if sep:
            out{{if .Repeats}}.setdefault(name, []).append(value){{else}}[name] = value{{end}}
        elif known[name]:
            out{{if .Repeats}}.setdefault(name, []).append("true"){{else}}[name] = "true"{{end}}
        elif i + 1 < len(args):
            i += 1
            out{{if .Repeats}}.setdefault(name, []).append(args[i]){{else}}[name] = args[i]{{end}}
        else:
            raise ConfigError(f"reading flag {name!r}: missing value")

        i += 1

    return out

{{- if or .Places .File}}


def _shown(text: str) -> str:
    return json.dumps(text, ensure_ascii=False)
{{- end}}
{{- if .Places}}


def _place_of(flags: dict[str, {{if .Repeats}}list[str]{{else}}str{{end}}], flag: str, variable: str) -> str:
    return f"--{flag}" if flag in flags else variable
{{- end}}
{{- if .Choices}}


def _parse_choice(place: str, name: str, raw: str, values: tuple[str, ...]) -> str:
    low = raw.encode(errors="surrogateescape").lower()
    for value in values:
        if value.encode().lower() == low:
            return value

    raise ConfigError(f"{place}: parsing {name} {{if .Secrets}}hidden{{else}}{_shown(raw)}{{end}}: the values are {', '.join(values)}")
{{- end}}
{{- if .Repeats}}


def _read_entries(name: str, flag: str, variable: str, flags: dict[str, list[str]]) -> list[str] | None:
    entries = flags.get(flag)
    place = "of a repeated flag"
    if entries is None:
        raw = os.environ.get(variable)
        if raw is None:
            return None

        entries, place = raw.split(","), "between two commas"

    if entries == [""]:
        return []

    if "" in entries:
        source = _place_of(flags, flag, variable)
        raise ConfigError(f"reading {name} from {source}: parsing {name} {{if .Secrets}}hidden as list{{else}}{_shown(','.join(entries))}{{end}}: an entry {place} is empty")

    return entries
{{- end}}
{{- if .Maps}}


def _parse_map(place: str, name: str, entries: list[str]) -> dict[str, str]:
    out: dict[str, str] = {}
    for entry in entries:
        key, sep, value = entry.partition("=")
{{- if .Secrets}}
        if not sep or key in out:
            raise ConfigError(f"reading {name} from {place}: parsing {name} hidden as map")
{{- else}}
        if not sep:
            raise ConfigError(f"reading {name} from {place}: parsing {name} {_shown(entry)}: an entry is written as name=value")

        if key in out:
            raise ConfigError(f"reading {name} from {place}: parsing {name} {_shown(entry)}: the name {_shown(key)} appears twice")
{{- end}}

        out[key] = value

    return out
{{- end}}
{{- if .File}}


_MISSING = "missing"
_MERGE = "merge"
_UNQUOTED = "unquoted"
_NUMBER_OR_BOOLEAN = re.compile(r"` + numberOrBoolean + `")


class _TextLoader(yaml.BaseLoader):
    """Reads every scalar as a text and marks a missing value, a merge key and an unquoted number or boolean."""

    def resolve(self, kind: Any, value: Any, implicit: Any) -> str:
        if kind is yaml.ScalarNode and implicit[0]:
            if value in ("", "~", "null", "Null", "NULL"):
                return _MISSING
            if value == "<<":
                return _MERGE
            if _NUMBER_OR_BOOLEAN.fullmatch(value):
                return _UNQUOTED

        return super().resolve(kind, value, implicit)


def _read_file(path: str, named: bool{{if .Secrets}}, place: str{{end}}) -> dict[str, Any]:
    if path == "":
        return {}

    prefix = f"reading config file {{if .Secrets}}{place}{{else}}{_shown(path)}{{end}}: "

    def at(mark: Any, cause: str) -> ConfigError:
{{- if .Secrets}}
        cause = {{quote (printf "the text is not shown because the file may contain %s" (names .Secrets))}}
{{- end}}
        where = "" if mark is None else f"line {mark.line + 1} column {mark.column + 1}: "

        return ConfigError(f"{prefix}{where}{cause}")

    def text_of(node: Any) -> str:
        if not isinstance(node, yaml.ScalarNode):
            raise at(node.start_mark, "a text belongs here")
        if node.tag == _MISSING:
            raise at(node.start_mark, "the value is missing")
        if node.tag not in (_MERGE, _UNQUOTED, "tag:yaml.org,2002:str"):
            raise at(node.start_mark, "the loader reads no YAML tag")

        try:
            return node.value.encode("utf-16", "surrogatepass").decode("utf-16")
        except UnicodeDecodeError:
            raise at(node.start_mark, "the text holds one half of a character") from None

    def string_of(node: Any) -> str:
        text = text_of(node)
        if node.tag == _UNQUOTED:
            raise at(node.start_mark, f'expected a string but found {text}, add quotes: "{text}"')

        return text

    def entries_of(node: Any) -> dict[str, tuple[Any, Any]]:
        if not isinstance(node, yaml.MappingNode):
            raise at(node.start_mark, "a map belongs here")

        found: dict[str, tuple[Any, Any]] = {}
        for key, value in node.value:
            name = text_of(key)
            if key.tag == _MERGE:
                raise at(key.start_mark, "the loader reads no merge key")
            if name in found:
                raise at(key.start_mark, f"the name {_shown(name)} appears twice")

            found[name] = (key, value)

        return found
{{- if .Lists}}

    def list_of(node: Any) -> list[str]:
        if not isinstance(node, yaml.SequenceNode):
            raise at(node.start_mark, "a list belongs here")

        return [string_of(entry) for entry in node.value]
{{- end}}
{{- if .Records}}

    def records_of(node: Any, fields: tuple[str, ...], optional: tuple[str, ...]) -> list[dict[str, str]]:
        if not isinstance(node, yaml.SequenceNode):
            raise at(node.start_mark, "a list belongs here")

        records = []
        for entry in node.value:
            record: dict[str, str] = {}
            for name, (key, value) in entries_of(entry).items():
                if name not in fields:
                    raise at(key.start_mark, f"unknown entry {_shown(name)}, the entries are {', '.join(fields)}")

                record[name] = string_of(value)

            for field in fields:
                if field not in record and field not in optional:
                    raise at(entry.start_mark, f"the entry {_shown(field)} is missing")

            records.append(record)

        return records
{{- end}}

    try:
        with open(path, "rb") as opened:
            body = opened.read()
    except OSError as error:
        if isinstance(error, FileNotFoundError) and not named:
            return {}

        raise ConfigError(f"{prefix}{error.strerror}") from None

    try:
        document = yaml.compose(body.decode(), Loader=_TextLoader)
    except UnicodeDecodeError:
        raise ConfigError(f"{prefix}the file is not valid UTF-8") from None
    except yaml.MarkedYAMLError as error:
        raise at(error.problem_mark, error.problem or "the file is no YAML") from None
    except (yaml.YAMLError, RecursionError, ValueError, OverflowError):
        raise at(None, "the file is no YAML") from None

    if document is None:
        return {}

    outside = {
{{- range .Outside}}
        {{quote (entry .)}}: {{quote (sources .)}},
{{- end}}
    }

    readers = {
{{- range .InFile}}
        {{quote (entry .)}}: {{if eq .Type "list"}}list_of{{else if eq .Type "map"}}lambda node: {string_of(key): string_of(value) for key, value in entries_of(node).values()}{{else if .HoldsRecords}}lambda node: records_of(node, ({{range .Fields}}{{quote .}}, {{end}}), ({{range .OptionalFields}}{{quote .}}, {{end}})){{else if .IsString}}string_of{{else}}text_of{{end}},
{{- end}}
    }

    file: dict[str, Any] = {}
    for name, (key, value) in entries_of(document).items():
        if name in outside:
            raise ConfigError(f"{prefix}entry {_shown(name)}: the path of this file depends on it, set it with {outside[name]}")

        if name not in readers:
            known = ", ".join(readers)
{{- if .Secrets}}
            where = f"line {key.start_mark.line + 1} column {key.start_mark.column + 1}"
            raise ConfigError(f"{prefix}{where}: unknown entry, expected {known}. The entry is not shown because the file may contain {{names .Secrets}}")
{{- else}}
            raise at(key.start_mark, f"unknown entry {_shown(name)}, expected {known}")
{{- end}}

        file[name] = readers[name](value)
{{range .InFile}}
{{- if .Filled}}
    if file.get({{quote (entry .)}}) == "":
        raise ConfigError(prefix + {{quote (printf "entry \"%s\": the value is empty" (entry .))}})
{{end}}
{{- if .Secret}}
    if 0 < len(file.get({{quote (entry .)}}, "")) < {{.Shortest}}:
        raise ConfigError(prefix + {{quote (printf "entry \"%s\": %s" (entry .) .TooShort)}})
{{end}}
{{- if eq .Type "enum"}}
    if {{quote (entry .)}} in file:
        _parse_choice(prefix + {{quote (printf "entry \"%s\"" (entry .))}}, {{quote .Name}}, file[{{quote (entry .)}}], ({{range .Values}}{{quote .}}, {{end}}))
{{else if or (eq .Type "int") (eq .Type "bool") (eq .Type "duration")}}
    if {{quote (entry .)}} in file:
        try:
            {{if eq .Type "int"}}int{{else if eq .Type "bool"}}_parse_bool{{else}}_parse_duration_ms{{end}}(file[{{quote (entry .)}}])
        except (ConfigError, ValueError):
            raise ConfigError(prefix + {{quote (printf "entry \"%s\": parsing " (entry .))}}{{if .Hidden}} + "{{.Name}} hidden as {{.Type}}"{{else if eq .Type "int"}} + _shown(file[{{quote (entry .)}}]) + " as int"{{else}} + "{{.Type}} " + _shown(file[{{quote (entry .)}}]){{end}}) from None
{{end}}
{{- end}}
    return file
{{- end}}

{{with .Binary}}
@dataclass(frozen=True)
class {{pascal .Name}}Config:
    """Config for {{.Name}}."""
{{range .Config}}
    {{snake .Name}}: {{fieldtype .}}
{{- with .Doc}}
    ""{{quote .}}""
{{- end}}
{{- end}}

    @classmethod
    def load(cls, args: list[str]) -> "{{pascal .Name}}Config":
        """Resolve config from flags then env then {{if $.File}}the config file then {{end}}defaults."""
        flags = _parse_flags(args, {
{{- range .Config}}{{if .Flag}}
            {{quote .Flag}}: {{if eq (pytype .Type) "bool"}}True{{else}}False{{end}},
{{- end}}{{end}}
        })

        values: dict[str, object] = {
{{- range .Config}}
            {{quote .Name}}: None,
{{- end}}
        }
{{- if .Config}}
        refused: list[ConfigError] = []
{{- end}}
{{range .Resolved}}
        with _gather(refused):
{{- if .HoldsRecords}}
            records = file.get({{quote (entry .)}})
            if records is None:
{{- if .Required}}
{{- template "missing" .}}
{{- else}}
                records = []
{{- end}}
            values[{{quote .Name}}] = records
{{else if .Repeats}}
            {{if eq .Type "list"}}texts{{else}}entries{{end}} = _read_entries({{quote .Name}}, {{quote .Flag}}, {{quote .Env}}, flags)
{{- if eq .Type "map"}}
            names = None if entries is None else _parse_map(_place_of(flags, {{quote .Flag}}, {{quote .Env}}), {{quote .Name}}, entries)
{{- end}}
{{- $held := "texts"}}{{if eq .Type "map"}}{{$held = "names"}}{{end}}
{{- if .InFile}}
            if {{$held}} is None:
                {{$held}} = file.get({{quote (entry .)}})
{{- end}}
            if {{$held}} is None:
{{- template "missing" .}}
{{- if not .Required}}
                {{$held}} = {{default .}}
{{- end}}
            values[{{quote .Name}}] = {{$held}}
{{else}}
            raw = None
{{- if .Flag}}
            if {{quote .Flag}} in flags:
                raw = flags[{{quote .Flag}}]{{if $.Repeats}}[-1]{{end}}
{{- end}}
{{- if .Env}}
            if raw is None:
                raw = os.environ.get({{quote .Env}})
{{- end}}
{{- if .RefusesNothing}}
            if raw == "":
                raise ConfigError("reading {{.Name}} from " + _place_of(flags, {{quote .Flag}}, {{quote .Env}}) + ": the value is empty")
{{- end}}
{{- if .InFile}}
            if raw is None:
                raw = file.get({{quote (entry .)}})
{{- end}}
{{- if and .Secret .RequiredWhen}}
            if raw == "" and {{holds .}}:
                raise ConfigError({{quote (printf "resolving %s: the secret is empty" .Waits)}})
{{- end}}
{{- if .ConfigFile}}
            named = raw is not None
{{- if .Hidden}}
            place = "from " + _place_of(flags, {{quote .Flag}}, {{quote .Env}}) if named else {{quote .Default}}
{{- end}}
{{- end}}
            if raw is None:
{{- template "missing" .}}
{{- if not .Required}}
                raw = {{default .}}
{{- end}}
{{- if and .Secret .Required}}
            if raw == "":
                raise ConfigError("resolving {{.Name}}: the secret is empty")
{{- end}}
{{- if .Secret}}
            if 0 < len(raw) < {{.Shortest}}:
                raise ConfigError("resolving {{.Name}}: {{.TooShort}}")
{{- end}}
{{- if eq .Type "enum"}}
            values[{{quote .Name}}] = _parse_choice("reading {{.Name}} from " + _place_of(flags, {{quote .Flag}}, {{quote .Env}}), {{quote .Name}}, raw, ({{range .Values}}{{quote .}}, {{end}}))
{{- else if .IsParsed}}
            try:
                values[{{quote .Name}}] = {{if eq .Type "duration"}}_parse_duration_ms{{else if eq .Type "bool"}}_parse_bool{{else}}int{{end}}(raw)
            except (ConfigError, ValueError):
                raise ConfigError("reading {{.Name}} from " + _place_of(flags, {{quote .Flag}}, {{quote .Env}}) + ": parsing {{if .Hidden}}{{.Name}} hidden as {{.Type}}"{{else if eq .Type "int"}}{{.Name}} " + _shown(raw) + " as int"{{else}}{{.Type}} " + _shown(raw){{end}}) from None
{{- else}}
            values[{{quote .Name}}] = raw
{{- end}}
{{- if .ConfigFile}}

        if values[{{quote .Name}}] is None:
            raise _together(refused)

        try:
            {{if $.InFile}}file = {{end}}_read_file(raw, named{{if .Hidden}}, place{{end}})
        except ConfigError as error:
            raise _together([*refused, error]) from None
{{- end}}
{{end}}{{end}}
{{- if .Config}}
        if refused:
            raise _together(refused)
{{end}}
        return cls(
{{- range .Config}}
            {{snake .Name}}=values[{{quote .Name}}],  # type: ignore[arg-type]
{{- end}}
        )

    def json(self) -> str:
        """Render the resolved config in the canonical cross language form."""
        return json.dumps({
{{- range .Config}}
            {{quote .Name}}: {{if .Secret}}"hidden"{{else}}self.{{snake .Name}}{{end}},
{{- end}}
        }, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
{{- if $.Secrets}}

    def __repr__(self) -> str:
        """Print the config and hide every secret value."""
        return f"{{pascal .Name}}Config({self.json()})"
{{- end}}

{{end}}
{{- define "missing"}}
{{- if .Required}}
                raise MissingRequiredError({{quote (printf "resolving %s: set it with %s" .Name (sources .))}})
{{- else}}
{{- if .Needs}}
                if None in ({{range .Needs}}values[{{quote .}}], {{end}}):
                    raise _UnknownDefault
{{- end}}
{{- if .RequiredWhen}}
                if {{holds .}}:
                    raise MissingRequiredError({{quote (printf "resolving %s: set it with %s" .Waits (sources .))}})
{{- end}}
{{- end}}
{{- end}}`))
