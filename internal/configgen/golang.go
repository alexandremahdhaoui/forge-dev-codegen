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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/surface"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

func emitGo(pkg string, b Binary) (File, error) {
	if err := checkFileEntries(b); err != nil {
		return File{}, err
	}

	view := viewOf(b, "//")
	view["Package"] = pkg
	view["NeedStrconv"] = b.holds(func(k Key) bool { return k.Type == TypeInt || k.Type == TypeBool })
	view["NeedTime"] = b.holds(func(k Key) bool { return k.Type == TypeDuration })

	file, err := render(goTmpl, "zz_generated.config.go", view)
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

func goDefault(k Key) string {
	parts := []string{}

	for _, part := range k.DefaultParts() {
		if part.Key != "" {
			parts = append(parts, "c."+rustname.Pascal(part.Key))

			continue
		}

		parts = append(parts, Quote(part.Text))
	}

	return strings.Join(parts, " + ")
}

func goEntries(k Key) string {
	if k.Type == TypeList {
		return "[]string{" + quoted(k.DefaultList, ", ") + "}"
	}

	entries := []string{}
	for _, name := range sortedNames(k.DefaultMap) {
		entries = append(entries, Quote(name)+": "+Quote(k.DefaultMap[name]))
	}

	return "map[string]string{" + strings.Join(entries, ", ") + "}"
}

var goFuncs = template.FuncMap{
	"pascal":  rustname.Pascal,
	"field":   func(k Key) string { return rustname.Pascal(k.Name) },
	"camel":   surface.Camel,
	"quote":   Quote,
	"quoted":  quoted,
	"entry":   fileEntry,
	"sources": sources,
	"default": goDefault,
	"holds": func(k Key) string {
		return "c." + rustname.Pascal(k.RequiredWhen.Key) + " == " + Quote(k.RequiredWhen.Equals)
	},
	"defaultentries": goEntries,
	"names":          fileNames,
	"parser": func(k Key) string {
		return map[Type]string{TypeInt: "strconv.Atoi", TypeBool: "strconv.ParseBool", TypeDuration: "time.ParseDuration"}[k.Type]
	},
	"flags": func(keys []Key) string {
		flags := make([]string, 0, len(keys))
		for _, key := range keys {
			if key.Flag != "" {
				flags = append(flags, "--"+key.Flag)
			}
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
		case TypeList:
			return "[]string"
		case TypeMap:
			return "map[string]string"
		default:
			return "string"
		}
	},
}

var goTmpl = template.Must(template.New("go").Funcs(goFuncs).Parse(`{{.Header}}
package {{.Package}}

import (
{{- if .File}}
	"bytes"
{{- end}}
	"encoding/json"
{{- if .Binary.Config}}
	"errors"
{{- end}}
	"fmt"
{{- if .File}}
	"io"
	"io/fs"
{{- end}}
{{- if .Binary.Config}}
	"os"
{{- end}}
	"regexp"
{{- if or .Repeats .Records}}
	"slices"
{{- end}}
{{- if .NeedStrconv}}
	"strconv"
{{- end}}
	"strings"
{{- if .File}}
	"sync"
{{- end}}
{{- if .NeedTime}}
	"time"
{{- end}}
{{- if .Secrets}}
	"unicode/utf8"
{{- end}}
{{- if .File}}

	"gopkg.in/yaml.v3"
{{- end}}
)

// ErrMissingRequired is returned when a required key has no value.
var ErrMissingRequired = fmt.Errorf("required config key has no value")

// ErrUnknownFlag is returned when argv holds a flag the spec does not declare.
var ErrUnknownFlag = fmt.Errorf("unknown flag")

var (
	loginInText = regexp.MustCompile("://[^ \\t\\r\\n]*@")
	queryInText = regexp.MustCompile("(://[^ \\t\\r\\n?#]*)[?#][^ \\t\\r\\n\"'\\x60]*")
)

type configError struct{ cause error }

func (e configError) Error() string {
	shown := loginInText.ReplaceAllString(e.cause.Error(), "://***@")

	return queryInText.ReplaceAllString(shown, "${1}?***")
}

func (e configError) Unwrap() error { return e.cause }
{{- if .Binary.Config}}

var errUnknownDefault = errors.New("the default names a refused value")

type configMistakes struct {
	found   error
	unknown map[string]bool
}

func (m *configMistakes) gather(name string, read func() error) {
	err := read()
	m.unknown[name] = err != nil

	if !errors.Is(err, errUnknownDefault) {
		m.found = errors.Join(m.found, err)
	}
}
{{- end}}
{{range .Binary.Config}}{{if .HoldsRecords}}
// {{.Record}} is one entry of {{.Name}}.
type {{.Record}} struct {
{{- $list := .}}
{{- range .Fields}}
	{{pascal .}} {{if $list.IsOptional .}}*string ` + "`json:\"{{.}},omitempty\"`" + `{{else}}string ` + "`json:{{quote .}}`" + `{{end}}
{{- end}}
}
{{end}}{{end}}
{{- range $loader := .Binary.Loaders}}
// {{pascal .Name}}Config is the config for {{.Doc}}.
type {{pascal .Name}}Config struct {
{{- range .Config}}
	// {{field .}} {{if .Spare}}belongs to other commands, and this command only checks its value.{{else}}{{.Doc}}{{end}}
	{{field .}} {{if .HoldsRecords}}[]{{.Record}}{{else}}{{gotype .Type}}{{end}} ` + "`json:{{if or .Secret .Spare}}\"-\"{{else}}{{quote .Name}}{{end}}`" + `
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

// Load{{pascal .Name}}Config resolves config for {{.Doc}}.
//
// Precedence is flag then env then {{if $.File}}config file then {{end}}default.
func Load{{pascal .Name}}Config(args []string) (_ {{pascal .Name}}Config, refused error) {
	defer func() {
		if refused != nil {
			refused = configError{cause: refused}
		}
	}()

	var c {{pascal .Name}}Config
{{- if .ReadsFile}}
	var file {{camel $.Binary.Name}}File
{{- end}}

	{{if .Config}}flags{{else}}_{{end}}, err := parseFlags(args, map[string]bool{
{{- range .Config}}{{if .Flag}}
		{{quote .Flag}}: {{if eq (gotype .Type) "bool"}}true{{else}}false{{end}},
{{- end}}{{end}}
	})
	if err != nil {
		return c, fmt.Errorf("parsing flags: %w", err)
	}
{{- if .Config}}

	mistakes := configMistakes{unknown: map[string]bool{}}
{{- end}}
{{range .Resolved}}{{if not (and .HoldsRecords .Spare)}}
{{- if .ConfigFile}}
	named := false
{{- if .Hidden}}
	place := {{quote .Default}}
{{- end}}
{{end}}
	// {{.Name}}
	mistakes.gather({{quote .Name}}, func() error {
{{- if .HoldsRecords}}
		c.{{field .}} = file.{{field .}}
		if c.{{field .}} == nil {
{{- if .Required}}
{{- template "missing" .}}
{{- else}}
			c.{{field .}} = []{{.Record}}{}
{{- end}}
		}
{{- else if .Repeats}}
		entries, ok, err := readEntries({{quote .Name}}, {{quote .Flag}}, {{quote .Env}}, flags)
		if err != nil {
			return err
		}
{{- if eq .Type "map"}}
		if ok {
			c.{{field .}}, err = parseMap({{quote .Name}}, entries)
			if err != nil {
				return fmt.Errorf("reading {{.Name}} from %s: %w", placeOf(flags, {{quote .Flag}}, {{quote .Env}}), err)
			}
		}
{{- else if .Spare}}
		if ok {
			c.{{field .}} = entries
		}
{{- else}}
		c.{{field .}} = entries
{{- end}}
{{- if not .Spare}}
{{- if .InFile}}
		if !ok {
			c.{{field .}}, ok = file.{{.Type}}s[{{quote (entry .)}}]
		}
{{- end}}
		if !ok {
{{- template "missing" .}}
{{- if not .Required}}
			c.{{field .}} = {{defaultentries .}}
{{- end}}
		}
{{- end}}
{{- else}}
		raw, ok := "", false
{{- if .Flag}}
		if v, found := flags[{{quote .Flag}}]; found {
			raw, ok = v{{if $.Repeats}}[len(v)-1]{{end}}, true
		}
{{- end}}
{{- if .Env}}
		if !ok {
			if v, found := os.LookupEnv({{quote .Env}}); found {
				raw, ok = v, true
			}
		}
{{- end}}
{{- if and .RefusesNothing (or .ConfigFile (not .Spare))}}
		if ok && raw == "" {
			return fmt.Errorf("reading {{.Name}} from %s: the value is empty", placeOf(flags, {{quote .Flag}}, {{quote .Env}}))
		}
{{- end}}
{{- if and .InFile (not .Spare)}}
		if !ok {
			raw, ok = file.texts[{{quote (entry .)}}]
		}
{{- end}}
{{- if and .Secret .RequiredWhen (not .Spare)}}
		if ok && raw == "" && {{holds .}} {
			return fmt.Errorf("resolving %s: the secret is empty", {{quote .Waits}})
		}
{{- end}}
{{- if .ConfigFile}}
		named = ok
{{- if .Hidden}}
		if named {
			place = "from " + placeOf(flags, {{quote .Flag}}, {{quote .Env}})
		}
{{- end}}
{{- end}}
{{- if not .Spare}}
		if !ok {
{{- template "missing" .}}
{{- if not .Required}}
			raw = {{default .}}
{{- end}}
		}
{{- else if .LocatesFile}}
{{- if .Default}}
{{- if .Needs}}
		if !ok {
{{- template "unknown" .}}
		}
{{- end}}
		if !ok{{range .References}} && c.{{pascal .}} != ""{{end}} {
			raw = {{default .}}
		}
{{- end}}
{{- else if ne (gotype .Type) "string"}}
		if ok {
{{- else if eq .Type "enum"}}
		if ok {
{{- end}}
{{- if and .Secret .Required (not .Spare)}}
		if raw == "" {
			return fmt.Errorf("resolving {{.Name}}: the secret is empty")
		}
{{- end}}
{{- if .Secret}}
		if raw != "" && utf8.RuneCountInString(raw) < {{.Shortest}} {
			return fmt.Errorf("resolving {{.Name}}: {{.TooShort}}")
		}
{{- end}}
{{- if eq (gotype .Type) "int"}}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return {{if .Hidden}}fmt.Errorf("parsing {{.Name}} hidden as int"){{else}}fmt.Errorf("parsing {{.Name}} %q as int: %w", raw, err){{end}}
		}
		c.{{field .}} = n
{{- else if eq (gotype .Type) "bool"}}
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return {{if .Hidden}}fmt.Errorf("parsing {{.Name}} hidden as bool"){{else}}fmt.Errorf("parsing {{.Name}} %q as bool: %w", raw, err){{end}}
		}
		c.{{field .}} = b
{{- else if eq (gotype .Type) "time.Duration"}}
		d, err := time.ParseDuration(raw)
		if err != nil {
			return {{if .Hidden}}fmt.Errorf("parsing {{.Name}} hidden as duration"){{else}}fmt.Errorf("parsing {{.Name}} %q as duration: %w", raw, err){{end}}
		}
		c.{{field .}} = d
{{- else if eq .Type "enum"}}
		choice, err := parseChoice({{quote .Name}}, raw, {{quoted .Values ", "}})
		if err != nil {
			return fmt.Errorf("reading {{.Name}} from %s: %w", placeOf(flags, {{quote .Flag}}, {{quote .Env}}), err)
		}
		c.{{field .}} = choice
{{- else}}
		c.{{field .}} = raw
{{- end}}
{{- if and .Spare (not .LocatesFile) (or (eq .Type "enum") (ne (gotype .Type) "string"))}}
		}
{{- end}}
{{- end}}

		return nil
	})
{{- if .ConfigFile}}
	if mistakes.unknown[{{quote .Name}}] {
		return c, mistakes.found
	}

	{{if $loader.ReadsFile}}file{{else}}_{{end}}, err = read{{pascal $.Binary.Name}}File(c.{{field .}}, named{{if .Hidden}}, place{{end}})
	if err != nil {
		return c, errors.Join(mistakes.found, err)
	}
{{- end}}
{{end}}{{end}}
	return c, {{if .Config}}mistakes.found{{else}}nil{{end}}
}

// JSON renders the resolved config in the canonical cross language form.
//
// Durations become integer milliseconds. Every language agrees on an integer.
func (c {{pascal .Name}}Config) JSON() (string, error) {
	m := map[string]any{
{{- range .Fields}}
		{{quote .Name}}: {{if .Secret}}"hidden"{{else if eq (gotype .Type) "time.Duration"}}c.{{field .}}.Milliseconds(){{else}}c.{{field .}}{{end}},
{{- end}}
	}

	b, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("encoding config: %w", err)
	}

	return string(b), nil
}
{{end}}
{{- if .File}}{{template "file" .}}{{end}}
{{- if .Places}}
func placeOf(flags map[string]{{if .Repeats}}[]{{end}}string, flag, variable string) string {
	if _, found := flags[flag]; found {
		return "--" + flag
	}

	return variable
}
{{end}}
{{- if .Choices}}
func parseChoice(name, raw string, values ...string) (string, error) {
	lower := func(text string) string {
		return strings.Map(func(r rune) rune {
			if 'A' <= r && r <= 'Z' {
				return r - 'A' + 'a'
			}

			return r
		}, text)
	}

	for _, value := range values {
		if lower(value) == lower(raw) {
			return value, nil
		}
	}

	return "", fmt.Errorf("parsing %s {{if .Secrets}}hidden{{else}}%q{{end}}: the values are %s", name, {{if not .Secrets}}raw, {{end}}strings.Join(values, ", "))
}
{{end}}
{{- if .Repeats}}
func readEntries(name, flag, variable string, flags map[string][]string) ([]string, bool, error) {
	entries, found := flags[flag]
	place := "of a repeated flag"

	if !found {
		raw, set := os.LookupEnv(variable)
		if !set {
			return nil, false, nil
		}

		entries, place = strings.Split(raw, ","), "between two commas"
	}

	if len(entries) == 1 && entries[0] == "" {
		return []string{}, true, nil
	}

	if slices.Contains(entries, "") {
		return nil, false, fmt.Errorf("reading %s from %s: parsing %s {{if .Secrets}}hidden as list{{else}}%q{{end}}: an entry %s is empty", name, placeOf(flags, flag, variable), name, {{if not .Secrets}}strings.Join(entries, ","), {{end}}place)
	}

	return entries, true, nil
}
{{end}}
{{- if .Maps}}
func parseMap(name string, entries []string) (map[string]string, error) {
	out := map[string]string{}

	for _, entry := range entries {
		key, value, written := strings.Cut(entry, "=")
{{- if .Secrets}}
		if _, taken := out[key]; taken || !written {
			return nil, fmt.Errorf("parsing %s hidden as map", name)
		}
{{- else}}
		if !written {
			return nil, fmt.Errorf("parsing %s %q: an entry is written as name=value", name, entry)
		}

		if _, taken := out[key]; taken {
			return nil, fmt.Errorf("parsing %s %q: the name %q appears twice", name, entry, key)
		}
{{- end}}

		out[key] = value
	}

	return out, nil
}
{{end}}
// parseFlags reads --key=value and --key value and bare --flag for bools.
//
// It rejects anything the spec does not declare. A silently ignored flag is
// worse than an error because the operator thinks the value took effect.
func parseFlags(args []string, known map[string]bool) (map[string]{{if .Repeats}}[]{{end}}string, error) {
	out := map[string]{{if .Repeats}}[]{{end}}string{}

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
			return nil, fmt.Errorf("%w, expected {{flags .Binary.Config}}. The flag is not shown because it may contain a secret", ErrUnknownFlag)
{{- else}}
			return nil, fmt.Errorf("checking flag %q: %w", name, ErrUnknownFlag)
{{- end}}
		}

		switch {
		case hasEq:
			out[name] = {{if .Repeats}}append(out[name], value){{else}}value{{end}}
		case isBool:
			out[name] = {{if .Repeats}}append(out[name], "true"){{else}}"true"{{end}}
		case i+1 < len(args):
			i++
			out[name] = {{if .Repeats}}append(out[name], args[i]){{else}}args[i]{{end}}
		default:
			return nil, fmt.Errorf("reading flag %q: missing value", name)
		}
	}

	return out, nil
}
{{- define "unknown"}}
{{- if .Needs}}
			if {{range $i, $name := .Needs}}{{if $i}} || {{end}}mistakes.unknown[{{quote $name}}]{{end}} {
				return errUnknownDefault
			}
{{end}}
{{- end}}
{{- define "missing"}}
{{- if .Required}}
			return fmt.Errorf("missing {{.Name}}: set it with {{sources .}}: %w", ErrMissingRequired)
{{- else if .RequiredWhen}}
			if {{holds .}} {
				return fmt.Errorf("missing %s: set it with {{sources .}}: %w", {{quote .Waits}}, ErrMissingRequired)
			}
{{end}}
{{- if not .Required}}
{{- template "unknown" .}}
{{- end}}
{{- $key := .}}
{{- range .Lacks}}
			if c.{{field .}} == "" {
				return fmt.Errorf("missing {{$key.Name}}: its default needs {{.Name}}, set {{$key.Name}} with {{sources $key}}, or set {{.Name}} with {{sources .}}: %w", ErrMissingRequired)
			}
{{end}}
{{- end}}
{{- define "file"}}
type {{camel .Binary.Name}}File struct {
	texts map[string]string
	lists map[string][]string
	maps  map[string]map[string]string
{{- range .InFile}}{{if .HoldsRecords}}
	{{field .}} []{{.Record}}
{{- end}}{{end}}
}

var configFromPipes = struct {
	sync.Mutex
	contents map[string][]byte
}{contents: map[string][]byte{}}

func contentOfTheConfigFile(path string) ([]byte, error) {
	if info, err := os.Stat(path); err != nil || info.Mode().IsRegular() {
		return os.ReadFile(path)
	}

	configFromPipes.Lock()
	defer configFromPipes.Unlock()

	if content, isRead := configFromPipes.contents[path]; isRead {
		return content, nil
	}

	content, err := os.ReadFile(path)
	if err == nil {
		configFromPipes.contents[path] = content
	}

	return content, err
}

func read{{pascal .Binary.Name}}File(path string, named bool{{if .Secrets}}, place string{{end}}) ({{camel .Binary.Name}}File, error) {
	file := {{camel .Binary.Name}}File{texts: map[string]string{}, lists: map[string][]string{}, maps: map[string]map[string]string{}}
	if path == "" {
		return file, nil
	}

	refuse := func(cause string) error {
		return fmt.Errorf("reading config file {{if .Secrets}}%s{{else}}%q{{end}}: %s", {{if .Secrets}}place{{else}}path{{end}}, cause)
	}

{{- if .Secrets}}

	const hidden = {{quote (printf "the text is not shown because the file may contain %s" (names .Secrets))}}

	at := func(node *yaml.Node, _ string) error {
		return refuse(fmt.Sprintf("line %d column %d: %s", node.Line, node.Column, hidden))
	}
{{- else}}

	at := func(node *yaml.Node, cause string) error {
		return refuse(fmt.Sprintf("line %d column %d: %s", node.Line, node.Column, cause))
	}
{{- end}}

	body, err := contentOfTheConfigFile(path)
	if errors.Is(err, fs.ErrNotExist) && !named {
		return file, nil
	}

	if err != nil {
		var failed *fs.PathError
		if errors.As(err, &failed) {
			err = failed.Err
		}

		return file, refuse(err.Error())
	}

	var document, second yaml.Node

	decoder := yaml.NewDecoder(bytes.NewReader(body))

	err = decoder.Decode(&document)
	if errors.Is(err, io.EOF) {
		return file, nil
	}

	if err != nil {
{{- if .Secrets}}
		if text, numbered := strings.CutPrefix(err.Error(), "yaml: line "); numbered {
			line, _, _ := strings.Cut(text, ":")

			return file, refuse("line " + line + ": " + hidden)
		}

		return file, refuse(hidden)
{{- else}}
		return file, refuse(err.Error())
{{- end}}
	}

	if err := decoder.Decode(&second); !errors.Is(err, io.EOF) {
		return file, refuse("the file holds a second document after ---, one file is one document")
	}

	names, nodes, err := readMap(document.Content[0], at)
	if err != nil {
		return file, err
	}

	for i, name := range names {
		switch name {
{{- range .Outside}}
		case {{quote (entry .)}}:
			return file, refuse("entry \"{{entry .}}\": the path of this file depends on it, set it with {{sources .}}")
{{- end}}
{{- range .InFile}}
{{- if eq .Type "list"}}
		case {{quote (entry .)}}:
			file.lists[name], err = readList(nodes[2*i+1], at)
{{- else if eq .Type "map"}}
		case {{quote (entry .)}}:
			file.maps[name], err = readTexts(nodes[2*i+1], at)
{{- else if .HoldsRecords}}
		case {{quote (entry .)}}:
			var records []map[string]*string

			records, err = readRecords(nodes[2*i+1], at, []string{ {{- quoted .Fields ", " -}} }, []string{ {{- quoted .OptionalFields ", " -}} })
			file.{{field .}} = []{{.Record}}{}
{{$list := .}}
			for _, record := range records {
				file.{{field .}} = append(file.{{field .}}, {{.Record}}{
{{- range .Fields}}
					{{pascal .}}: {{if not ($list.IsOptional .)}}*{{end}}record[{{quote .}}],
{{- end}}
				})
			}
{{- else}}
		case {{quote (entry .)}}:
			file.texts[name], err = read{{if .IsString}}String{{else}}Text{{end}}(nodes[2*i+1], at)
{{- end}}
{{- end}}
		default:
{{- if .Secrets}}
			return file, refuse(fmt.Sprintf("line %d column %d: unknown entry, expected %s. The entry is not shown because the file may contain %s", nodes[2*i].Line, nodes[2*i].Column, {{quote (names .InFile)}}, {{quote (names .Secrets)}}))
{{- else}}
			return file, at(nodes[2*i], fmt.Sprintf("unknown entry %q, expected %s", name, {{quote (names .InFile)}}))
{{- end}}
		}
{{- if .InFile}}

		if err != nil {
			return file, err
		}
{{- end}}
	}
{{range .InFile}}
{{- if .Filled}}
	if raw, ok := file.texts[{{quote (entry .)}}]; ok && raw == "" {
		return file, refuse("entry \"{{entry .}}\": the value is empty")
	}
{{end}}
{{- if .Secret}}
	if raw := file.texts[{{quote (entry .)}}]; raw != "" && utf8.RuneCountInString(raw) < {{.Shortest}} {
		return file, refuse("entry \"{{entry .}}\": {{.TooShort}}")
	}
{{end}}
{{- if eq .Type "enum"}}
	if raw, ok := file.texts[{{quote (entry .)}}]; ok {
		if _, err := parseChoice({{quote .Name}}, raw, {{quoted .Values ", "}}); err != nil {
			return file, refuse("entry \"{{entry .}}\": " + err.Error())
		}
	}
{{else if parser .}}
	if raw, ok := file.texts[{{quote (entry .)}}]; ok {
		if _, err := {{parser .}}(raw); err != nil {
			return file, refuse({{if .Hidden}}"entry \"{{entry .}}\": parsing {{.Name}} hidden as {{.Type}}"{{else if eq .Type "int"}}fmt.Sprintf("entry \"{{entry .}}\": parsing %q as int", raw){{else}}fmt.Sprintf("entry \"{{entry .}}\": parsing {{.Type}} %q", raw){{end}})
		}
	}
{{end}}
{{- end}}
	return file, nil
}

func readMap(node *yaml.Node, at func(*yaml.Node, string) error) ([]string, []*yaml.Node, error) {
	held := node
	if node.Kind == yaml.AliasNode {
		held = node.Alias
	}

	if held.Kind != yaml.MappingNode {
		return nil, nil, at(node, "a map belongs here")
	}

	names := []string{}

	for i := 0; i < len(held.Content); i += 2 {
		if held.Content[i].Tag == "!!merge" {
			return nil, nil, at(held.Content[i], "the loader reads no merge key")
		}

		name, err := readText(held.Content[i], at)
		if err != nil {
			return nil, nil, err
		}

		for _, earlier := range names {
			if earlier == name {
				return nil, nil, at(held.Content[i], fmt.Sprintf("the name %q appears twice", name))
			}
		}

		names = append(names, name)
	}

	return names, held.Content, nil
}

func readText(node *yaml.Node, at func(*yaml.Node, string) error) (string, error) {
	held := node
	if node.Kind == yaml.AliasNode {
		held = node.Alias
	}

	switch {
	case held.Kind != yaml.ScalarNode:
		return "", at(node, "a text belongs here")
	case held.Style&yaml.TaggedStyle != 0 && held.Tag != "!!str":
		return "", at(node, "the loader reads no YAML tag")
	case held.Tag == "!!null":
		return "", at(node, "the value is missing")
	default:
		return held.Value, nil
	}
}
{{- $strings := false}}{{range .InFile}}{{if .HoldsStrings}}{{$strings = true}}{{end}}{{end}}
{{- if $strings}}

var numberOrBoolean = regexp.MustCompile("^(` + numberOrBoolean + `)$")

func readString(node *yaml.Node, at func(*yaml.Node, string) error) (string, error) {
	held := node
	if node.Kind == yaml.AliasNode {
		held = node.Alias
	}

	if held.Kind == yaml.ScalarNode && held.Style == 0 && numberOrBoolean.MatchString(held.Value) {
		return "", at(node, fmt.Sprintf("expected a string but found %s, add quotes: \"%s\"", held.Value, held.Value))
	}

	return readText(node, at)
}
{{- end}}
{{- if .Lists}}

func readList(node *yaml.Node, at func(*yaml.Node, string) error) ([]string, error) {
	held := node
	if node.Kind == yaml.AliasNode {
		held = node.Alias
	}

	if held.Kind != yaml.SequenceNode {
		return nil, at(node, "a list belongs here")
	}

	texts := []string{}

	for _, entry := range held.Content {
		text, err := readString(entry, at)
		if err != nil {
			return nil, err
		}

		texts = append(texts, text)
	}

	return texts, nil
}
{{- end}}
{{- if .Records}}

func readRecords(node *yaml.Node, at func(*yaml.Node, string) error, fields, optional []string) ([]map[string]*string, error) {
	held := node
	if node.Kind == yaml.AliasNode {
		held = node.Alias
	}

	if held.Kind != yaml.SequenceNode {
		return nil, at(node, "a list belongs here")
	}

	records := []map[string]*string{}

	for _, entry := range held.Content {
		names, nodes, err := readMap(entry, at)
		if err != nil {
			return nil, err
		}

		record := map[string]*string{}

		for i, name := range names {
			if !slices.Contains(fields, name) {
				return nil, at(nodes[2*i], fmt.Sprintf("unknown entry %q, the entries are %s", name, strings.Join(fields, ", ")))
			}

			text, err := readString(nodes[2*i+1], at)
			if err != nil {
				return nil, err
			}

			record[name] = &text
		}

		for _, field := range fields {
			if record[field] == nil && !slices.Contains(optional, field) {
				return nil, at(entry, fmt.Sprintf("the entry %q is missing", field))
			}
		}

		records = append(records, record)
	}

	return records, nil
}
{{- end}}
{{- if .Maps}}

func readTexts(node *yaml.Node, at func(*yaml.Node, string) error) (map[string]string, error) {
	names, nodes, err := readMap(node, at)
	if err != nil {
		return nil, err
	}

	texts := map[string]string{}

	for i, name := range names {
		if _, err := readString(nodes[2*i], at); err != nil {
			return nil, err
		}

		texts[name], err = readString(nodes[2*i+1], at)
		if err != nil {
			return nil, err
		}
	}

	return texts, nil
}
{{- end}}
{{end}}
`))
