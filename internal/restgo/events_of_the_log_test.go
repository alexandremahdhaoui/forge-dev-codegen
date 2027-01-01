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

package restgo_test

import (
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

type eventOfTheLog struct {
	form     *regexp.Regexp
	severity string
	onlyIn   string
}

func event(severity, form string) eventOfTheLog {
	return eventOfTheLog{severity: severity, form: regexp.MustCompile(form)}
}

func (e eventOfTheLog) in(language string) eventOfTheLog {
	e.onlyIn = language

	return e
}

var eventsOfTheLog = []eventOfTheLog{
	event("ERROR", `the first line\nthe second line`),
	event("ERROR", `^(accepting no connection|http: Accept error: )`),
	event("ERROR", `^accepting no health check`).in("Rust"),
	event("ERROR", `^ending \w+: it still runs 5s after the stop signal$`),
	event("ERROR", `^reading the parameter `),
	event("ERROR", `googleVerifierJwksUrl`),
	event("ERROR", `losing the last metrics, `),
	event("ERROR", ` spans, because `),
	event("ERROR", textOfACrash),
	event("ERROR", `^the events of ".+" wait, because this failed: `),
	event("INFO", `^sending the events of ".+" works again\. `),
	event("INFO", `^the program stops before it sent all events of ".+"\. `),
	event("WARN", `^verifying the ticket: refused: `),
	event("ERROR", `injects this error`),
	event("ERROR", `calling \\?"getPlace\\?": `),
	event("ERROR", `calling \\?"getAccount\\?": `),
	event("WARN", `^refusing \w+: the text is longer than the limit of `),
	event("WARN", `^refusing \w+: the limit of \d+ openRequests is reached$`),
	event("WARN", `^refusing a token for GoogleVerifier: `),
	event("WARN", `^calling the login server of GoogleVerifier: no answer came `),
	event("WARN", `^calling \w+: no answer came `),
	event("WARN", `^ending a health check: it took longer than `),
	event("WARN", `^ending a health check: its request is longer than `),
	event("WARN", `^refusing a request: its headers are longer than the limit of `),
	event("WARN", `^ending a connection: the client kept it open `).in("Rust"),
	event("WARN", `^ending a connection: the headers of a request did not arrive `),
	event("WARN", `^ending a connection: the client did not read its answer within `),
	event("WARN", `^refusing \w+: the text did not arrive within `),
	event("WARN", `^ending \w+: the server stops before the rest of the text has arrived$`),
	event("WARN", `^the stream \w+ is (an unknown number of|\d+) events? behind and must read the state again$`),
	event("WARN", ` a test can make the ports of this program fail, because `),
}

type seenEvent struct {
	event    int
	language string
}

var seenEvents sync.Map

func (p *program) bodiesOf(t *testing.T, stderr string) string {
	t.Helper()

	for _, line := range programtest.LogLines(t, stderr) {
		isKnown := false

		for i, known := range eventsOfTheLog {
			if isKnown = known.form.MatchString(line.Body); !isKnown {
				continue
			}

			seenEvents.Store(seenEvent{event: i, language: p.language}, true)

			if line.SeverityText != known.severity {
				t.Errorf("the %s server prints %s, want %s for the line %q", p.language, line.SeverityText, known.severity, line.Body)
			}

			break
		}

		if !isKnown {
			t.Errorf("the table of the log has no event for a line of the %s server: %s %q", p.language, line.SeverityText, line.Body)
		}
	}

	return programtest.BodiesOf(t, stderr)
}

func checkThatEachEventWasSeen(t *testing.T) {
	t.Helper()

	for i, known := range eventsOfTheLog {
		for _, language := range []string{"Go", "Rust"} {
			_, wasSeen := seenEvents.Load(seenEvent{event: i, language: language})
			if wants := known.onlyIn == "" || known.onlyIn == language; wasSeen != wants {
				t.Errorf("the event %s was seen in %s: %t, want %t", known.form, language, wasSeen, wants)
			}
		}
	}
}

func compareTheLongestLine(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const (
		longestLine = 16_384
		longestText = 15_360
	)

	for name, test := range map[string]struct {
		letter      string
		count, kept int
	}{
		"a text that fits":               {letter: "a", count: longestText, kept: longestText},
		"a text with one byte more":      {letter: "a", count: longestText + 1, kept: longestText},
		"a text of two megabytes":        {letter: "a", count: 2 << 20, kept: longestText},
		"letters with two bytes":         {letter: "é", count: 20_000, kept: longestText / 2},
		"letters with four bytes":        {letter: "🦀", count: 20_000, kept: longestText / 4},
		"quotes":                         {letter: `"`, count: 20_000, kept: longestText / 2},
		"lines":                          {letter: "\n", count: 20_000, kept: longestText / 2},
		"letters that need six bytes":    {letter: "\x01", count: 20_000, kept: longestText / 6},
		"line separators of JavaScript":  {letter: "\u2028", count: 20_000, kept: longestText / 6},
		"letters that stand for a fault": {letter: "\uFFFD", count: 20_000, kept: longestText / 6},
	} {
		want := strings.Repeat(test.letter, test.kept)
		if test.kept < test.count {
			want += fmt.Sprintf("... cut, the whole text has %d bytes", test.count*len(test.letter))
		}

		for _, p := range []*program{inGo, inRust} {
			var stderr strings.Builder

			command := exec.Command(p.probe, "http://127.0.0.1:1", "1", ticket, "log", test.letter, fmt.Sprint(test.count))
			command.Env, command.Stderr = []string{}, &stderr

			if err := command.Run(); err != nil {
				t.Fatalf("%s: the probe in %s ends with %v\n%s", name, p.language, err, shorten(stderr.String()))
			}

			if stderr.Len() > longestLine {
				t.Errorf("%s: a line in %s has %d bytes, want at most %d", name, p.language, stderr.Len(), longestLine)
			}

			lines := programtest.LogLines(t, stderr.String())
			if len(lines) != 1 {
				t.Fatalf("%s: %s prints %d lines, want 1", name, p.language, len(lines))
			}

			if got := lines[0].Body; got != want {
				t.Errorf("%s: %s prints the text %s, want %s", name, p.language, shorten(got), shorten(want))
			}
		}
	}
}
