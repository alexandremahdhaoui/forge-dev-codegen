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

package changecases

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	Secret      = "typed-secret"
	FromHistory = "history"

	list    = "change a.txt\n  - old\n  + new\n"
	oldLine = "  - 1 line is not shown because it may contain a secret\n"
	newLine = "  + 1 line is not shown because it may contain a secret\n"
	inexact = "  the file has too many repeated lines for an exact comparison\n"
	endings = "  2 equal lines get another line ending\n"
)

type Case struct {
	Name   string
	Words  []string
	Code   int
	Stdout string
	Stderr string
}

func files() map[string]string {
	written := map[string]string{
		"old":             "same\nold\nsame\n",
		"new":             "same\nnew\nsame\n",
		"short":           "same\nold\nsame",
		"control":         "same\nred \x1b[31m\ttab\nsame\n",
		"binary":          "\xff\x00\xfe",
		"other-binary":    "\xff\x00\xfd",
		"around":          "a\npassword: old-secret\nb\n",
		"changed-around":  "A\npassword: old-secret\nB\n",
		"json":            "{\n  \"token\": \"old-secret\"\n}\n",
		"longer-json":     "{\n  \"token\": \"old-secret\",\n  \"mood\": \"calm\"\n}\n",
		"twice":           "1\nx\n2\nx\n3\n",
		"once":            "4\nx\n5\n",
		"mixed":           "a\r\nb\nc\n",
		"mixed-elsewhere": "a\nb\r\nX\n",
	}

	for name, count := range map[string]int{"few": 1000, "many": 1001} {
		repeated := strings.Repeat("x\n", count)
		written[name] = "a\n" + repeated + "b\n"
		written["changed-"+name] = "A\n" + repeated + "B\n"
	}

	return written
}

func several(count, text string) string {
	return strings.ReplaceAll(text, "1 line is not shown because it", count+" lines are not shown because they")
}

func Cases() []Case {
	twoOldLines, twoNewLines := several("2", oldLine), several("2", newLine)

	return []Case{
		{"a warning before a text", []string{"show", "warning"}, 0, "shown\n", "a run stopped\n"},
		{"a warning before a preview", []string{"preview", "warning", "old", "new"}, 0, list, "a run stopped\n"},
		{"a preview without a warning", []string{"preview", "quiet", "old", "new"}, 0, list, ""},
		{"a recovery and a file that it kept", []string{"write", "recovered", "old", "new"}, 0, list + "Done\n", "The last command stopped before its end. Undone changes: 1. Completed changes: 2.\nKept: recovered.txt\n"},
		{"a recovery that failed", []string{"write", "unrecovered", "old", "new"}, 1, "", "Kept: unrecovered.txt\nThe command stopped before its end: the disk is full\n"},
		{"a file that a complete run kept", []string{"write", "kept", "old", "new"}, 0, list + "Done\n", "Kept: done.txt\n"},
		{"a file that a failed run kept", []string{"write", "failed", "old", "new"}, 1, list, "cannot fetch\n\\u{1b}[31mthe disk\ncannot push\nKept: failed.txt\nThe command stopped before its end: the disk is full\n"},
		{"a secret in a warning", []string{"show", Secret}, 0, "shown\n", "a run with hidden stopped\n"},
		{"a secret in the name of a file", []string{"write", Secret, "old", "new"}, 0, "change a.txt\n" + oldLine + newLine + "Done\n", "Kept: hidden.txt\n"},
		{"a secret list without an entry", []string{"preview", "no secret entry", "old", "new"}, 0, "change a.txt\n" + oldLine + newLine, ""},
		{"an old secret between two changes", []string{"preview", "no secret entry", "around", "changed-around"}, 0, "change a.txt\n" + twoOldLines + twoNewLines, ""},
		{"an old secret in a changed line", []string{"preview", "no secret entry", "json", "longer-json"}, 0, "change a.txt\n" + oldLine + twoNewLines, ""},
		{"a new file of a secret command", []string{"preview", "no secret entry", "missing", "new"}, 0, "change a.txt\n  + same\n  + new\n  + same\n", ""},
		{"a renamed file of a secret command", []string{"preview", "no secret entry", "missing", "json", FromHistory}, 0, "change a.txt\n" + several("3", newLine), ""},
		{"a renamed file without a secret", []string{"preview", "quiet", "missing", "new", FromHistory}, 0, "change a.txt\n  + same\n  + new\n  + same\n", ""},
		{"a removed file", []string{"preview", "quiet", "old", "missing"}, 0, "change a.txt\n  - same\n  - old\n  - same\n1 file will be removed\n", ""},
		{"an announcement before the list", []string{"write", "announcement", "old", "new"}, 0, "line 14 gets lost: a\tb\\u{1b}[31m\n" + list + "Done\n", ""},
		{"an announcement is no change", []string{"write", "only an announcement", "old", "new"}, 0, "line 14 gets lost: a\tb\\u{1b}[31m\nNothing to do\n", ""},
		{"a run that does everything and fails after", []string{"write", "failure", "old", "new"}, 1, list + "Done\n", "cannot fetch\n\\u{1b}[31mthe disk\ncannot push\n"},
		{
			"a run without an answer still tells the failures",
			[]string{"ask", "failure", "old", "new"},
			1,
			list + "Perform this change? [y/N] ",
			"cannot fetch\n\\u{1b}[31mthe disk\ncannot push\nCanceled, the question got no answer. Use --force to apply the changes without a question\n",
		},
		{"a run without a change that fails after", []string{"write", "only a failure", "old", "new"}, 1, "Nothing to do\n", "cannot fetch\n\\u{1b}[31mthe disk\ncannot push\n"},
		{"a preview of a run that fails after", []string{"preview", "failure", "old", "new"}, 1, list, "cannot fetch\n\\u{1b}[31mthe disk\ncannot push\n"},
		{"a run that saves only its record", []string{"write", "only the record", "old", "new"}, 0, "Nothing to do\n", "Kept: record\n"},
		{"a preview saves no record", []string{"preview", "only the record", "old", "new"}, 0, "Nothing to do\n", ""},
		{"an equal line between two changes", []string{"preview", "quiet", "around", "changed-around"}, 0, "change a.txt\n  - a\n  + A\n  - b\n  + B\n", ""},
		{"an old line twice and a new once", []string{"preview", "quiet", "twice", "once"}, 0, "change a.txt\n  - 1\n  + 4\n  - 2\n  - x\n  - 3\n  + 5\n", ""},
		{"as many repeated lines as allowed", []string{"preview", "quiet", "few", "changed-few"}, 0, "change a.txt\n  - a\n  + A\n  - b\n  + B\n", ""},
		{
			"more repeated lines than allowed",
			[]string{"preview", "quiet", "many", "changed-many"},
			0,
			"change a.txt\n" + inexact + "  - a\n" + strings.Repeat("  - x\n", 1001) + "  - b\n  + A\n" + strings.Repeat("  + x\n", 1001) + "  + B\n", "",
		},
		{
			"more repeated lines than allowed in a secret command",
			[]string{"preview", "no secret entry", "many", "changed-many"},
			0,
			"change a.txt\n" + inexact + several("1003", oldLine+newLine), "",
		},
		{"equal lines with other line endings", []string{"preview", "quiet", "mixed", "mixed-elsewhere"}, 0, "change a.txt\n  - c\n  + X\n" + endings, ""},
		{"line endings of a secret command", []string{"preview", "no secret entry", "mixed", "mixed-elsewhere"}, 0, "change a.txt\n" + oldLine + newLine + endings, ""},
		{"a control character in a file", []string{"preview", "quiet", "old", "control"}, 0, "change a.txt\n  - old\n  + red \\u{1b}[31m\ttab\n", ""},
		{"a file that is no text", []string{"preview", "quiet", "binary", "new"}, 0, "change a.txt\n  - 3 bytes that are no text\n  + same\n  + new\n  + same\n", ""},
		{"two files of one size without text", []string{"preview", "quiet", "binary", "other-binary"}, 0, "change a.txt\n  the difference has no visible line\n", ""},
		{"a last line that loses its line end", []string{"preview", "quiet", "old", "short"}, 0, "change a.txt\n  the last line loses its line break\n", ""},
	}
}

func Check(t *testing.T, program string, cases []Case) {
	t.Helper()

	home := t.TempDir()

	for name, content := range files() {
		if err := os.WriteFile(filepath.Join(home, name), []byte(content), 0o600); err != nil {
			t.Fatalf("writing %s: %v", name, err)
		}
	}

	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			command := exec.Command(program, c.Words...)
			command.Dir, command.Stdout, command.Stderr = home, &stdout, &stderr

			err := command.Run()

			var exited *exec.ExitError
			if err != nil && !errors.As(err, &exited) {
				t.Fatalf("starting the program: %v", err)
			}

			if code := command.ProcessState.ExitCode(); code != c.Code || stdout.String() != c.Stdout || stderr.String() != c.Stderr {
				t.Errorf("exit code %d, want %d\nstdout\n%s\nwant\n%s\nstderr\n%s\nwant\n%s", code, c.Code, &stdout, c.Stdout, &stderr, c.Stderr)
			}
		})
	}
}
