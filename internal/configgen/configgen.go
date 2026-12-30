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
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type File struct {
	Path    string
	Content string
}

const (
	LangGo         = "go"
	LangRust       = "rust"
	LangPython     = "python"
	LangTypeScript = "typescript"
)

func Emit(language, pkg string, b Binary) (File, error) {
	b.Config, b.Resolved = hiddenBesideASecret(b.Config), hiddenBesideASecret(b.Resolved)

	switch language {
	case "", LangGo:
		return emitGo(pkg, b)
	case LangRust:
		return emitRust(b)
	case LangPython:
		return emitPython(b)
	case LangTypeScript:
		return emitTypeScript(b)
	default:
		return File{}, refusal.In(refusal.Config, fmt.Errorf(
			"no emitter for language %q, the languages are go, python, rust and typescript", language), "language")
	}
}

func hiddenBesideASecret(all []Key) []Key {
	keys, hidden := slices.Clone(all), slices.ContainsFunc(all, func(k Key) bool { return k.Secret })

	for i := range keys {
		keys[i].Hidden = hidden
	}

	return keys
}

func refuseCommands(language string, b Binary) error {
	mistakes := []error{}

	if len(b.Commands) > 0 {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("the Spec schema names x-commands and the %s emitter has no such rule yet", language), "x-commands"))
	}

	for _, k := range b.Config {
		if k.General {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("key %q carries x-general and the %s emitter has no such rule yet", k.Name, language), "properties", k.Name))
		}
	}

	return errors.Join(append(mistakes, checkFileEntries(b))...)
}

func checkFileEntries(b Binary) error {
	mistakes := []error{}
	for _, k := range b.Config {
		mistakes = append(mistakes, refusal.At(checkFileEntry(k, b.Config), "properties", k.Name))
	}

	return errors.Join(mistakes...)
}

func checkFileEntry(key Key, all []Key) error {
	for _, other := range all {
		if other.Name == key.Name {
			return nil
		}

		if key.InFile && other.InFile && fileEntry(other) == fileEntry(key) {
			return fmt.Errorf("key %q: the entry %s of the config file already belongs to key %q", key.Name, fileEntry(key), other.Name)
		}
	}

	return nil
}

func (b Binary) holds(is func(Key) bool) bool { return slices.ContainsFunc(b.Config, is) }

func viewOf(b Binary, comment string) map[string]any {
	return map[string]any{
		"Header":  header(comment),
		"Binary":  b,
		"Secrets": b.Secrets(),
		"File":    b.holds(func(k Key) bool { return k.ConfigFile }),
		"InFile":  slices.DeleteFunc(slices.Clone(b.Config), func(k Key) bool { return !k.InFile }),
		"Outside": slices.DeleteFunc(slices.Clone(b.Config), func(k Key) bool { return k.InFile }),
		"Choices": b.holds(func(k Key) bool { return k.Type == TypeEnum }),
		"Lists":   b.holds(func(k Key) bool { return k.Type == TypeList }),
		"Maps":    b.holds(func(k Key) bool { return k.Type == TypeMap }),
		"Records": b.holds(Key.HoldsRecords),
		"Repeats": b.holds(Key.Repeats),
		"Parsed":  b.holds(Key.IsParsed),
		"Places":  b.namesPlaces(),
	}
}

const numberOrBoolean = `[-+]?(0[xX][0-9a-fA-F]+(_[0-9a-fA-F]+)*|0[oO][0-7]+(_[0-7]+)*|0[bB][01]+(_[01]+)*|[1-9][0-9]*(_[0-9]+)+|([0-9]+[.]?[0-9]*|[.][0-9]+)([eE][-+]?[0-9]+)?|[.](inf|Inf|INF))|[.](nan|NaN|NAN)|[tT][rR][uU][eE]|[fF][aA][lL][sS][eE]|[yY]([eE][sS])?|[nN][oO]?|[oO][nN]|[oO][fF][fF]`

func (k Key) Repeats() bool { return k.Type == TypeList || k.Type == TypeMap }

func (k Key) IsParsed() bool {
	return k.Type == TypeInt || k.Type == TypeBool || k.Type == TypeDuration
}

func (b Binary) namesPlaces() bool {
	return b.holds(func(k Key) bool {
		return k.Type == TypeEnum || k.Repeats() || k.RefusesNothing() || k.ConfigFile && k.Hidden
	})
}

func (k Key) IsString() bool { return k.Type == TypeString || k.Type == TypeEnum }

func (k Key) HoldsStrings() bool { return k.IsString() || k.Repeats() || k.HoldsRecords() }

func (k Key) HoldsRecords() bool { return k.Type == TypeRecords }

func (k Key) Record() string { return rustname.Pascal(k.Name) + "Entry" }

func (k Key) IsOptional(property string) bool { return slices.Contains(k.OptionalFields, property) }

func (k Key) RefusesNothing() bool { return k.Filled && !k.Secret }

func (k Key) Waits() string {
	return fmt.Sprintf("%s when %s is %s", k.Name, k.RequiredWhen.Key, k.RequiredWhen.Equals)
}

func quoted(values []string, between string) string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, Quote(value))
	}

	return strings.Join(out, between)
}

func fileNames(keys []Key) string {
	names := make([]string, 0, len(keys))
	for _, key := range keys {
		names = append(names, fileEntry(key))
	}

	return strings.Join(names, ", ")
}

type part struct {
	Text string
	Key  string
}

func (k Key) DefaultParts() []part {
	parts, rest := []part{}, k.Default

	for _, name := range k.References() {
		text, after, _ := strings.Cut(rest, "{"+name+"}")
		parts = append(parts, part{Text: text}, part{Key: name})
		rest = after
	}

	parts = append(parts, part{Text: rest})

	return slices.DeleteFunc(parts, func(p part) bool { return len(parts) > 1 && p == part{} })
}

func render(tmpl *template.Template, path string, data map[string]any) (File, error) {
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return File{}, fmt.Errorf("rendering %s: %w", path, err)
	}

	return File{Path: path, Content: buf.String()}, nil
}

func (k Key) TooShort() string {
	return fmt.Sprintf("the secret is shorter than %d characters, a short text is easy to guess and can stand inside an ordinary word", k.Shortest)
}

func (b Binary) Secrets() []Key {
	return slices.DeleteFunc(slices.Clone(b.Config), func(k Key) bool { return !k.Secret })
}

func fieldName(s string) string {
	return rustname.Snake(s)
}

func OneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func Quote(text string) string {
	var b strings.Builder

	for _, r := range text {
		switch {
		case r == '\\' || r == '"':
			b.WriteRune('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\r':
			b.WriteString(`\r`)
		case r < ' ' || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteRune(r)
		}
	}

	return `"` + b.String() + `"`
}

func header(comment string) string {
	return fmt.Sprintf(
		"%s Code generated by configgen-gen (forge-dev-codegen). DO NOT EDIT.\n%s Source: spec.yaml\n",
		comment, comment,
	)
}
