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

package cases_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type sandbox struct {
	t    *testing.T
	root string
}

var hexadecimalOrKey = regexp.MustCompile("SHA256:[0-9A-Za-z+/]{43}|[0-9a-fA-F]+")

func newSandbox(t *testing.T) sandbox {
	t.Helper()

	for name, value := range map[string]string{
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "Sample", "GIT_AUTHOR_EMAIL": "sample@example.org",
		"GIT_COMMITTER_NAME": "Sample", "GIT_COMMITTER_EMAIL": "sample@example.org",
	} {
		t.Setenv(name, value)
	}

	return sandbox{t: t, root: t.TempDir()}
}

func (s sandbox) path(name string) string { return filepath.Join(s.root, name) }

func (s sandbox) text(text string) string { return strings.ReplaceAll(text, "SANDBOX", s.root) }

func (s sandbox) hidden(text string) string {
	return hexadecimalOrKey.ReplaceAllStringFunc(strings.ReplaceAll(text, s.root, "SANDBOX"), func(word string) string {
		if strings.HasPrefix(word, "SHA256:") {
			return "KEY"
		}

		if len(word) == 40 {
			return "HASH"
		}

		return word
	})
}

func (s sandbox) run(line string) string {
	s.t.Helper()

	command := exec.Command("sh", "-ec", line)
	command.Dir = s.root

	var said strings.Builder

	command.Stderr = &said

	printed, err := command.Output()
	if err != nil {
		s.t.Fatalf("%s ended with %v: %s", line, err, said.String())
	}

	return strings.TrimRight(string(printed), " \n")
}

func (s sandbox) prints(line, want string) {
	s.t.Helper()

	if got := s.run(line); got != want {
		s.t.Errorf("%s prints\n%s\nwant\n%s", line, got, want)
	}
}

func (s sandbox) answers(got, want string, err error) {
	s.t.Helper()

	if err != nil {
		s.t.Fatalf("the call was refused: %s", s.hidden(err.Error()))
	}

	if err := os.WriteFile(s.path("answer"), []byte(got), 0o600); err != nil {
		s.t.Fatal(err)
	}

	if got = s.hidden(got); got != want {
		s.t.Errorf("the answer is\n%s\nwant\n%s", got, want)
	}
}

func (s sandbox) refuses(err error, want string) {
	s.t.Helper()

	if err == nil {
		s.t.Fatalf("the call was accepted\nwant %s", want)
	}

	if got := s.hidden(err.Error()); !strings.Contains(got, want) {
		s.t.Errorf("the refusal is\n%s\nwant\n%s", got, want)
	}
}

func (s sandbox) shows(got, want []string, err error) {
	s.t.Helper()

	if err != nil {
		s.t.Fatalf("the changes were refused: %s", s.hidden(err.Error()))
	}

	for i := range got {
		got[i] = s.hidden(got[i])
	}

	if !slices.Equal(got, want) {
		s.t.Errorf("the list shows\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
