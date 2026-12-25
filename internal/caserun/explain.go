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

package caserun

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

type explanation struct {
	job

	tool string
	text strings.Builder
}

var wordWithoutQuotes = regexp.MustCompile(`^[A-Za-z0-9_./=:,@+-]+$`)

func (s Stage) Explain(name string) (string, bool, error) {
	at := slices.IndexFunc(s.Cases, func(c vectorcase.Case) bool { return c.Name == name })
	if at == -1 {
		return "", false, nil
	}

	j, err := s.jobOf(s.Cases[at])
	if err != nil {
		return "", true, err
	}

	e := explanation{job: j, tool: s.Tool}
	e.line("%s", name)

	for i, r := range j.Runs {
		e.explain(i+1, r)
	}

	return e.text.String(), true, nil
}

func (e *explanation) line(format string, values ...any) {
	fmt.Fprintf(&e.text, format+"\n", values...)
}

func (e *explanation) explain(number int, r run) {
	e.line("\n%d. the run of the case %s", number, r.Case)

	if number > 1 {
		e.line("   keeps the files of the run before it")
	}

	for _, given := range r.Files {
		e.line("   writes %s with %s and the mode %o", given.Path, shown(given.Text), e.modeOfTheGiven(given.Path))
	}

	e.line("   starts %s in a sandbox without a network and with an empty home directory", e.tool)

	for i, word := range r.Words {
		e.line("     word %d  %s", i+1, word)
	}

	for _, variable := range e.variables() {
		e.line("     variable %s", variable)
	}

	if r.Stdin != "" {
		e.line("   types %q", r.Stdin)
	}

	if len(r.Editor) > 0 {
		e.explainEditor(r.Editor)
		e.line("   stops each step after %s", e.StepLimit)
	} else {
		e.line("   stops after %s", e.StepLimit)
	}

	e.line("   expects the exit code %d", r.Exit)

	if len(r.Editor) == 0 {
		e.line("   expects stdout %q", r.Stdout)
	}

	e.line("   expects stderr %q", r.Stderr)
	e.explainFiles(r)

	if len(r.Editor) == 0 {
		e.line("   by hand, without the sandbox:\n%s", e.script(number, r))
	}
}

func (e *explanation) explainEditor(steps []vectorcase.Step) {
	e.line("   talks to the program as an editor")

	for i, step := range steps {
		e.line("     step %d  %s in %s", i+1, step.Title(), step.File)

		if step.Text != "" {
			e.line("       new text of the file %q", step.Text)
		}

		if answer := step.Answer(); len(answer) > 0 {
			e.line("       expects %q", answer)
		}

		if step.Findings != nil {
			e.line("       expects the findings %q", step.Findings)
		}

		for _, other := range slices.Sorted(maps.Keys(step.OtherFindings)) {
			e.line("       expects the findings of %s %q", other, step.OtherFindings[other])
		}
	}
}

func (e *explanation) explainFiles(r run) {
	for _, expected := range r.Changed {
		if expected.Gone {
			e.line("   expects that %s is gone", expected.Path)
			continue
		}

		e.line("   expects %s with %s", expected.Path, shown(expected.Text))
	}

	for _, changed := range slices.Sorted(maps.Keys(r.Modes)) {
		e.line("   expects the mode %o of %s", r.Modes[changed], changed)
	}

	e.line("   expects the mode %o of every other new file and no other change", e.ModeOfANewFile)
}

func shown(content []byte) string {
	if !utf8.Valid(content) || slices.Contains(content, 0) {
		return fmt.Sprintf("%d bytes that are no text", len(content))
	}

	return strconv.Quote(string(content))
}

func (e *explanation) variables() []string {
	variables := []string{"PATH=" + searchPath}

	for _, name := range e.Undeclared {
		variables = append(variables, name+"="+valueOfAnUndeclaredVariable)
	}

	for _, place := range e.Places {
		variables = append(variables, place.Variable+"={"+place.Name+"}")
	}

	return variables
}

func (e *explanation) script(number int, r run) string {
	lines := []string{}

	if number == 1 {
		lines = append(lines, `cd "$(mktemp -d)"`)

		for _, place := range e.Places {
			if place.Variable == home {
				lines = append(lines, "mkdir "+place.Name)
			}
		}
	}

	for _, given := range r.Files {
		if directory := path.Dir(given.Path); directory != "." {
			lines = append(lines, "mkdir -p "+e.word(directory))
		}

		lines = append(lines, fmt.Sprintf("printf -- %s > %s", e.shell(string(given.Text), formatOf), e.word(given.Path)))

		if e.modeOfTheGiven(given.Path) == modeOfAProgram {
			lines = append(lines, "chmod 755 "+e.word(given.Path))
		}
	}

	words := []string{"env", "-i"}
	for _, word := range slices.Concat(e.variables(), []string{e.tool}, r.Words) {
		words = append(words, e.word(word))
	}

	command := strings.Join(words, " ")
	if r.Stdin == "" {
		lines = append(lines, command+" < /dev/null")
	} else {
		lines = append(lines, fmt.Sprintf("printf -- %s | %s", e.shell(r.Stdin, formatOf), command))
	}

	return "     " + strings.Join(lines, "\n     ")
}

func (e *explanation) word(text string) string {
	return e.shell(text, func(part string) string {
		if wordWithoutQuotes.MatchString(part) {
			return part
		}

		return "'" + strings.ReplaceAll(part, "'", `'\''`) + "'"
	})
}

func (e *explanation) shell(text string, quoted func(string) string) string {
	var written strings.Builder

	for text != "" {
		at, next := len(text), vectorcase.Place{}

		for _, place := range e.Places {
			if found := strings.Index(text, "{"+place.Name+"}"); found != -1 && found < at {
				at, next = found, place
			}
		}

		if at > 0 {
			written.WriteString(quoted(text[:at]))
		}

		if at == len(text) {
			break
		}

		written.WriteString(`"$PWD/` + next.Name + `"`)
		text = text[at+len(next.Name)+len("{}"):]
	}

	return cmp.Or(written.String(), "''")
}

func formatOf(part string) string {
	var written strings.Builder

	text := []byte(part)

	for len(text) > 0 {
		letter, size := utf8.DecodeRune(text)

		switch {
		case letter == '\n':
			written.WriteString(`\n`)
		case letter == '%':
			written.WriteString(`%%`)
		case letter == '\\':
			written.WriteString(`\\`)
		case letter == '\'':
			written.WriteString(`'\''`)
		case letter < ' ' || letter == utf8.RuneError && size == 1:
			fmt.Fprintf(&written, `\%03o`, text[0])
		default:
			written.Write(text[:size])
		}

		text = text[size:]
	}

	return "'" + written.String() + "'"
}
