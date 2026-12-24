// Copyright 2024 Alexandre Mahdhaoui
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

package lsprust_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func TestTheServerOfTheDemoAnswersAnEditorAndNamesAWrongEnd(t *testing.T) {
	root := copyOfTheDemo(t)
	programtest.Build(t, root)
	target := t.TempDir()

	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")
	programtest.MustCargo(t, root, target, "build", "--bins")
	programtest.CheckLayers(t, root, target)

	command := exec.Command(filepath.Join(target, "debug", "menu"), "lsp", "--menu-dir", root)
	command.Env = []string{"HOME=" + root}

	out, err := command.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "menu: running lsp: the client closed the connection without the message exit") {
		t.Fatalf("wanted the reason of the end, got %v\n%s", err, out)
	}
}
