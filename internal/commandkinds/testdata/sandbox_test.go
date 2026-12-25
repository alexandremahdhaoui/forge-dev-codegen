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
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type sandbox struct {
	t    *testing.T
	root string
}

func newSandbox(t *testing.T) sandbox { return sandbox{t: t, root: t.TempDir()} }

func (s sandbox) path(name string) string { return filepath.Join(s.root, name) }

func (s sandbox) text(text string) string { return strings.ReplaceAll(text, "SANDBOX", s.root) }

func (s sandbox) hidden(text string) string { return strings.ReplaceAll(text, s.root, "SANDBOX") }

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
