// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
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
	"slices"
	"strings"

	document "gopkg.in/yaml.v3"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

func (e *explanation) explainStory(s Stage, c vectorcase.Case) error {
	started := 0

	for i, step := range slices.Concat(c.Steps, c.Cleanup) {
		if i == len(c.Steps) {
			e.line("\nthe cleanup runs after the last step, and also after a step that fails")
		}

		e.outside, e.values = s.namesFromOutside(c, step), step.Values()
		e.line("\n%d. %s, line %d", i+1, step.Title(), step.Line)

		if step.Within != 0 {
			e.line("   repeats the step for %s with a pause of %s until the result is right", step.Within, s.RepeatPause)
		}

		if step.Call != nil {
			if err := e.explainCall(s, step.Call); err != nil {
				return err
			}

			continue
		}

		started++

		r, err := s.shownRunOf(step)
		if err != nil {
			return err
		}

		e.explain(started, r)
	}

	return nil
}

func (s Stage) shownRunOf(step vectorcase.StoryStep) (run, error) {
	if step.Run != nil {
		return runOf(*step.Run)
	}

	r, err := runOf(*step.Program)
	if err != nil {
		return run{}, err
	}

	if r.Binary, err = s.programAt(r.Words[0]); err != nil {
		return run{}, err
	}

	r.Words = r.Words[1:]

	return r, nil
}

func (e *explanation) explainCall(s Stage, call *vectorcase.Call) error {
	target, o, err := s.Targets.Of(call)
	if err != nil {
		return err
	}

	r, err := requestOf(call, o, values{})
	if err != nil {
		return err
	}

	e.line("   sends %s %s to {%s}, the document is %s", r.method, e.readable(r.path), target.Name, target.Document)

	for _, one := range r.query {
		e.line("     query %s is %s", one.name, one.value)
	}

	for _, one := range r.headers {
		e.line("     header %s is %s", one.name, one.value)
	}

	if r.body != nil {
		e.line("     body %s", r.body)
	}

	e.line("   stops after %s", e.StepLimit)
	e.line("   expects the status %d", call.Status)

	if call.Body != nil {
		e.explainBody("body", call.Body)
	}

	e.values = append(e.values, target.Name)
	e.line("   by hand:\n     %s", e.curl(r, target.Name))

	return nil
}

func (e *explanation) explainBody(at string, want *document.Node) {
	switch want.Kind {
	case document.AliasNode:
		e.explainBody(at, want.Alias)
	case document.MappingNode:
		for i := 0; i < len(want.Content); i += 2 {
			e.explainBody(at+"."+want.Content[i].Value, want.Content[i+1])
		}
	case document.SequenceNode:
		e.line("   expects %d values in %s", len(want.Content), at)

		for i, entry := range want.Content {
			e.explainBody(fmt.Sprintf("%s[%d]", at, i), entry)
		}
	default:
		shown := want.Value
		if isText(want) {
			shown = shownJSON(want.Value)
		}

		e.line("   expects %s in %s", shown, at)
	}
}

func (e *explanation) curl(r request, server string) string {
	words := []string{"curl", "-i", "-X", r.method}

	if r.body != nil {
		words = append(words, "-H", quotedWord("Content-Type: "+typeOfABody), "-d", e.withValues(string(r.body), quotedWord))
	}

	for _, one := range r.headers {
		words = append(words, "-H", e.withValues(one.name+": "+one.value, quotedWord))
	}

	address := e.withValues(e.readable(r.address("{"+server+"}")), quotedWord)

	return strings.Join(append(words, strings.Replace(address, "$"+server, "${"+server+"#"+schemeWithoutEncryption+"}", 1)), " ")
}

func (e *explanation) readable(address string) string {
	for _, name := range e.values {
		address = strings.ReplaceAll(address, "%7B"+name+"%7D", "{"+name+"}")
	}

	return address
}

func (e *explanation) withValues(text string, quoted func(string) string) string {
	var written strings.Builder

	end := 0

	for _, at := range vectorcase.Value.FindAllStringSubmatchIndex(text, -1) {
		name := text[at[2]:at[3]]
		if !slices.Contains(e.values, name) {
			continue
		}

		if at[0] > end {
			written.WriteString(quoted(text[end:at[0]]))
		}

		written.WriteString(`"$` + name + `"`)
		end = at[1]
	}

	if end < len(text) {
		written.WriteString(quoted(text[end:]))
	}

	return cmp.Or(written.String(), "''")
}
