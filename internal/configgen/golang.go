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
	"fmt"
	"go/format"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

func emitGo(pkg string, b Binary) (File, error) {
	if err := refuseRustOnly(LangGo, b); err != nil {
		return File{}, err
	}

	needStrconv, needTime := false, false

	for _, k := range b.Config {
		switch k.Type {
		case TypeInt, TypeBool:
			needStrconv = true
		case TypeDuration:
			needTime = true
		}
	}

	file, err := render(goTmpl, "zz_generated.config.go", map[string]any{
		"Header":      header("//"),
		"Package":     pkg,
		"Binary":      b,
		"NeedStrconv": needStrconv,
		"NeedTime":    needTime,
		"Secrets":     b.Secrets(),
	})
	if err != nil {
		return File{}, err
	}

	formatted, err := format.Source([]byte(file.Content))
	if err != nil {
		return File{}, fmt.Errorf("formatting %s: %w", file.Path, err)
	}

	file.Content = string(formatted)

	return file, nil
}

var goFuncs = template.FuncMap{
	"pascal": rustname.Pascal,
	"quote":  Quote,
	"flags": func(keys []Key) string {
		flags := make([]string, 0, len(keys))
		for _, key := range keys {
			flags = append(flags, "--"+key.Flag)
		}

		slices.Sort(flags)

		return strings.Join(flags, ", ")
	},
	"gotype": func(t Type) string {
		switch t {
		case TypeInt:
			return "int"
		case TypeBool:
			return "bool"
		case TypeDuration:
			return "time.Duration"
		default:
			return "string"
		}
	},
}

var goTmpl = template.Must(template.New("go").Funcs(goFuncs).Parse(`{{.Header}}
package {{.Package}}

import (
	"encoding/json"
	"fmt"
{{- if .Binary.Config}}
	"os"
{{- end}}
{{- if .NeedStrconv}}
	"strconv"
{{- end}}
	"strings"
{{- if .NeedTime}}
	"time"
{{- end}}
{{- if .Secrets}}
	"unicode/utf8"
{{- end}}
)

// ErrMissingRequired is returned when a required key has no value.
var ErrMissingRequired = fmt.Errorf("required config key has no value")

// ErrUnknownFlag is returned when argv holds a flag the spec does not declare.
var ErrUnknownFlag = fmt.Errorf("unknown flag")
{{with .Binary}}
// {{pascal .Name}}Config is the config for {{.Name}}.
type {{pascal .Name}}Config struct {
{{- range .Config}}
	// {{pascal .Name}} {{.Doc}}
	{{pascal .Name}} {{gotype .Type}} ` + "`json:{{if .Secret}}\"-\"{{else}}{{quote .Name}}{{end}}`" + `
{{- end}}
}
{{- if $.Secrets}}

// Format prints the config and hides every secret value.
func (c {{pascal .Name}}Config) Format(f fmt.State, _ rune) {
	text, err := c.JSON()
	if err != nil {
		text = err.Error()
	}

	_, _ = fmt.Fprint(f, "{{pascal .Name}}Config", text)
}
{{- end}}

// Load{{pascal .Name}}Config resolves config for {{.Name}}.
//
// Precedence is flag then env then default.
func Load{{pascal .Name}}Config(args []string) ({{pascal .Name}}Config, error) {
	var c {{pascal .Name}}Config

	{{if .Config}}flags{{else}}_{{end}}, err := parseFlags(args, map[string]bool{
{{- range .Config}}{{if .Flag}}
		{{quote .Flag}}: {{if eq (gotype .Type) "bool"}}true{{else}}false{{end}},
{{- end}}{{end}}
	})
	if err != nil {
		return c, fmt.Errorf("parsing flags: %w", err)
	}
{{range .Config}}
	// {{.Name}}
	{
		raw, ok := "", false
{{- if .Flag}}
		if v, found := flags[{{quote .Flag}}]; found {
			raw, ok = v, true
		}
{{- end}}
{{- if .Env}}
		if !ok {
			if v, found := os.LookupEnv({{quote .Env}}); found {
				raw, ok = v, true
			}
		}
{{- end}}
		if !ok {
{{- if .Required}}
			return c, fmt.Errorf("resolving {{.Name}}: %w", ErrMissingRequired)
{{- else}}
			raw = {{quote .Default}}
{{- end}}
		}
{{- if and .Secret .Required}}
		if raw == "" {
			return c, fmt.Errorf("resolving {{.Name}}: the secret is empty")
		}
{{- end}}
{{- if .Secret}}
		if raw != "" && utf8.RuneCountInString(raw) < {{.Shortest}} {
			return c, fmt.Errorf("resolving {{.Name}}: {{.TooShort}}")
		}
{{- end}}
{{- if eq (gotype .Type) "int"}}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return c, {{if .Hidden}}fmt.Errorf("parsing {{.Name}} hidden as int"){{else}}fmt.Errorf("parsing {{.Name}} %q as int: %w", raw, err){{end}}
		}
		c.{{pascal .Name}} = n
{{- else if eq (gotype .Type) "bool"}}
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return c, {{if .Hidden}}fmt.Errorf("parsing {{.Name}} hidden as bool"){{else}}fmt.Errorf("parsing {{.Name}} %q as bool: %w", raw, err){{end}}
		}
		c.{{pascal .Name}} = b
{{- else if eq (gotype .Type) "time.Duration"}}
		d, err := time.ParseDuration(raw)
		if err != nil {
			return c, {{if .Hidden}}fmt.Errorf("parsing {{.Name}} hidden as duration"){{else}}fmt.Errorf("parsing {{.Name}} %q as duration: %w", raw, err){{end}}
		}
		c.{{pascal .Name}} = d
{{- else}}
		c.{{pascal .Name}} = raw
{{- end}}
	}
{{end}}
	return c, nil
}

// JSON renders the resolved config in the canonical cross language form.
//
// Durations become integer milliseconds. Every language agrees on an integer.
func (c {{pascal .Name}}Config) JSON() (string, error) {
	m := map[string]any{
{{- range .Config}}
		{{quote .Name}}: {{if .Secret}}"hidden"{{else if eq (gotype .Type) "time.Duration"}}c.{{pascal .Name}}.Milliseconds(){{else}}c.{{pascal .Name}}{{end}},
{{- end}}
	}

	b, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("encoding config: %w", err)
	}

	return string(b), nil
}
{{end}}
// parseFlags reads --key=value and --key value and bare --flag for bools.
//
// It rejects anything the spec does not declare. A silently ignored flag is
// worse than an error because the operator thinks the value took effect.
func parseFlags(args []string, known map[string]bool) (map[string]string, error) {
	out := map[string]string{}

	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			continue
		}
		a = strings.TrimPrefix(a, "--")

		name, value, hasEq := strings.Cut(a, "=")
		isBool, declared := known[name]
		if !declared {
{{- if .Secrets}}
			return nil, fmt.Errorf("checking flags: the name of an unknown flag is hidden, the flags are {{flags .Binary.Config}}: %w", ErrUnknownFlag)
{{- else}}
			return nil, fmt.Errorf("checking flag %q: %w", name, ErrUnknownFlag)
{{- end}}
		}

		switch {
		case hasEq:
			out[name] = value
		case isBool:
			out[name] = "true"
		case i+1 < len(args):
			i++
			out[name] = args[i]
		default:
			return nil, fmt.Errorf("reading flag %q: missing value", name)
		}
	}

	return out, nil
}
`))
