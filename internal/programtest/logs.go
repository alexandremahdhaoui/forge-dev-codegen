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

package programtest

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	timeOfALine = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$`)
	severities  = []string{"INFO", "WARN", "ERROR"}
)

type LogLine struct {
	Time         string         `json:"time"`
	Service      string         `json:"service"`
	Version      string         `json:"version"`
	SeverityText string         `json:"severityText"`
	Body         string         `json:"body"`
	TraceID      string         `json:"traceId"`
	SpanID       string         `json:"spanId"`
	DurationMs   *float64       `json:"durationMs"`
	Attributes   map[string]any `json:"attributes"`
}

func (l LogLine) isAboutTheUse() bool {
	return l.Body == "request ended" || l.Body == "session started" || strings.HasPrefix(l.Body, "session ended")
}

func (l LogLine) Text(attribute string) string {
	text, _ := l.Attributes[attribute].(string)

	return text
}

func CompleteLines(printed string) string {
	return printed[:strings.LastIndexByte(printed, '\n')+1]
}

func LogLines(t *testing.T, stderr string) []LogLine {
	t.Helper()

	return slices.DeleteFunc(allLines(t, stderr), LogLine.isAboutTheUse)
}

func LinesAboutTheUse(t *testing.T, stderr string) []LogLine {
	t.Helper()

	return slices.DeleteFunc(allLines(t, stderr), func(l LogLine) bool { return !l.isAboutTheUse() })
}

func allLines(t *testing.T, stderr string) []LogLine {
	t.Helper()

	all := []LogLine{}

	for text := range strings.Lines(stderr) {
		var line LogLine

		decoder := json.NewDecoder(strings.NewReader(text))
		decoder.DisallowUnknownFields()

		if err := decoder.Decode(&line); err != nil {
			t.Fatalf("a line of the server is no log line: %v\n%s", err, text)
		}

		if !timeOfALine.MatchString(line.Time) || line.Service == "" || line.Version == "" || line.Body == "" || !slices.Contains(severities, line.SeverityText) {
			t.Fatalf("a log line misses a field or has a wrong one\n%s", text)
		}

		all = append(all, line)
	}

	return all
}

func BodiesOf(t *testing.T, stderr string) string {
	t.Helper()

	var bodies strings.Builder
	for _, line := range LogLines(t, stderr) {
		bodies.WriteString(line.Body + "\n")
	}

	return bodies.String()
}
