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
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

type explanation struct {
	job

	tool    string
	text    strings.Builder
	outside []string
	values  []string
}

var wordWithoutQuotes = regexp.MustCompile(`^[A-Za-z0-9_./=:,@+-]+$`)

func (s Stage) Explain(name string) (string, bool, error) {
	at := slices.IndexFunc(s.Cases, func(c vectorcase.Case) bool { return c.Name == name })
	if at == -1 {
		return "", false, nil
	}

	j, err := s.jobOf(name)
	if err != nil {
		return "", true, err
	}

	e := explanation{job: j, tool: s.Tool}
	e.line("%s", name)

	if s.Cases[at].IsAStory() {
		err := e.explainStory(s, s.Cases[at])

		return e.text.String(), true, err
	}

	runs, err := s.runsOf(s.Cases[at])
	if err != nil {
		return "", true, err
	}

	for i, r := range runs {
		e.line("\n%d. the run of the case %s", i+1, r.Case)
		e.explain(i+1, r)
	}

	return e.text.String(), true, nil
}

func (e *explanation) line(format string, values ...any) {
	fmt.Fprintf(&e.text, format+"\n", values...)
}

func (e *explanation) reach() string {
	if len(e.outside) == 0 {
		return "without a network"
	}

	return "that reaches only the addresses in {" + strings.Join(e.outside, "} and {") + "}"
}

func (e *explanation) explain(number int, r run) {
	if number > 1 {
		e.line("   keeps the files of the run before it")
	}

	for _, given := range r.Files {
		w := e.writeOf(given)
		e.line("   writes %s with %s and the mode %o", w.Path, shown(w.Text), w.Mode)
	}

	planned := e.programOf(r)

	e.line("   starts %s in a sandbox %s and with an empty home directory", cmp.Or(r.Binary, e.tool), e.reach())

	for i, word := range planned.Words {
		e.line("     word %d  %q", i+1, word)
	}

	for _, variable := range planned.Variables {
		e.line("     variable %s", variable)
	}

	if planned.Stdin != "" {
		e.line("   types %q", planned.Stdin)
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

func (e *explanation) script(number int, r run) string {
	lines := []string{}

	if number == 1 {
		lines = append(lines, `cd "$(mktemp -d)"`, fmt.Sprintf("umask %03o", umask))

		for _, directory := range e.directoriesBeforeTheFirstRun() {
			lines = append(lines, "mkdir "+quotedWord(directory))
		}
	}

	for _, given := range r.Files {
		w := e.writeOf(given)
		file := quotedWord(w.Path)

		if w.Directory != "." {
			lines = append(lines, "mkdir -p "+quotedWord(w.Directory))
		}

		lines = append(lines,
			"rm -fd "+file,
			fmt.Sprintf("printf -- %s > %s", e.shell(string(w.Text), formatOf), file),
			fmt.Sprintf("chmod %o %s", w.Mode, file))
	}

	planned := e.programOf(r)

	words := []string{"env", "-i"}
	for _, word := range slices.Concat(planned.Variables, []string{cmp.Or(r.Binary, e.tool)}, planned.Words) {
		words = append(words, e.shell(word, quotedWord))
	}

	lines = append(lines, fmt.Sprintf("printf -- %s | %s", e.withValues(planned.Stdin, formatOf), strings.Join(words, " ")))

	return "     " + strings.Join(lines, "\n     ")
}

func quotedWord(text string) string {
	if wordWithoutQuotes.MatchString(text) {
		return text
	}

	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

func (e *explanation) shell(text string, quoted func(string) string) string {
	var written strings.Builder

	for _, one := range e.piecesOf(text) {
		if one.Place != "" {
			written.WriteString(`"$PWD/` + one.Place + `"`)
			continue
		}

		written.WriteString(e.withValues(one.Text, quoted))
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
