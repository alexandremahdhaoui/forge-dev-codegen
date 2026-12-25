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
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

func emitPython(b Binary) (File, error) {
	if err := refuseRustOnly(LangPython, b); err != nil {
		return File{}, err
	}

	return render(pyTmpl, "zz_generated_config.py", map[string]any{
		"Header":  header("#"),
		"Binary":  b,
		"Secrets": b.Secrets(),
	})
}

var pyFuncs = template.FuncMap{
	"pascal": rustname.Pascal,
	"snake":  fieldName,
	"quote":  Quote,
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

Precedence is flag then env then default. Durations are integer milliseconds.
"""

from __future__ import annotations

import json
import os
import re
from dataclasses import dataclass


class ConfigError(Exception):
    """Raised when config cannot be resolved."""


class MissingRequiredError(ConfigError):
    """Raised when a required key has no value."""


class UnknownFlagError(ConfigError):
    """Raised when argv holds a flag the spec does not declare."""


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


def _parse_flags(args: list[str], known: dict[str, bool]) -> dict[str, str]:
    """Read --key=value and --key value and bare --flag for bools."""
    out: dict[str, str] = {}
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
            raise UnknownFlagError(f"checking flags: the name of an unknown flag is hidden, the flags are {flags}")
{{- else}}
            raise UnknownFlagError(f"checking flag {name!r}")
{{- end}}

        if sep:
            out[name] = value
        elif known[name]:
            out[name] = "true"
        elif i + 1 < len(args):
            i += 1
            out[name] = args[i]
        else:
            raise ConfigError(f"reading flag {name!r}: missing value")

        i += 1

    return out

{{with .Binary}}
@dataclass(frozen=True)
class {{pascal .Name}}Config:
    """Config for {{.Name}}."""
{{range .Config}}
    {{snake .Name}}: {{pytype .Type}}
{{- with .Doc}}
    ""{{quote .}}""
{{- end}}
{{- end}}

    @classmethod
    def load(cls, args: list[str]) -> "{{pascal .Name}}Config":
        """Resolve config from flags then env then defaults."""
        flags = _parse_flags(args, {
{{- range .Config}}{{if .Flag}}
            {{quote .Flag}}: {{if eq (pytype .Type) "bool"}}True{{else}}False{{end}},
{{- end}}{{end}}
        })

        values: dict[str, object] = {}
{{range .Config}}
        raw = None
{{- if .Flag}}
        if {{quote .Flag}} in flags:
            raw = flags[{{quote .Flag}}]
{{- end}}
{{- if .Env}}
        if raw is None:
            raw = os.environ.get({{quote .Env}})
{{- end}}
        if raw is None:
{{- if .Required}}
            raise MissingRequiredError("resolving {{.Name}}")
{{- else}}
            raw = {{quote .Default}}
{{- end}}
{{- if and .Secret .Required}}
        if raw == "":
            raise ConfigError("resolving {{.Name}}: the secret is empty")
{{- end}}
{{- if .Secret}}
        if 0 < len(raw) < {{.Shortest}}:
            raise ConfigError("resolving {{.Name}}: {{.TooShort}}")
{{- end}}
{{- if and .Hidden (ne .Type "string")}}
        try:
            values[{{quote .Name}}] = {{if eq .Type "duration"}}_parse_duration_ms{{else if eq .Type "bool"}}_parse_bool{{else}}int{{end}}(raw)
        except (ConfigError, ValueError):
            raise ConfigError("parsing {{.Name}} hidden as {{.Type}}") from None
{{- else if eq (pytype .Type) "int"}}
{{- if eq (printf "%s" .Type) "duration"}}
        values[{{quote .Name}}] = _parse_duration_ms(raw)
{{- else}}
        try:
            values[{{quote .Name}}] = int(raw)
        except ValueError as e:
            raise ConfigError(f"parsing {{.Name}} {raw!r} as int") from e
{{- end}}
{{- else if eq (pytype .Type) "bool"}}
        values[{{quote .Name}}] = _parse_bool(raw)
{{- else}}
        values[{{quote .Name}}] = raw
{{- end}}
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

{{end}}`))
