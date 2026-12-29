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

package gomodule_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
)

func TestTheNameAndTheMissingLibrariesOfAModuleComeFromItsFile(t *testing.T) {
	root := t.TempDir()

	const content = "module example.test/hello\n\ngo 1.26\n\nrequire one.test/a v1.0.0\n\nrequire (\n\ttwo.test/b v1.0.0 // indirect\n)\n"
	if err := os.WriteFile(filepath.Join(root, gomodule.File), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	if name, err := gomodule.Name(root); err != nil || name != "example.test/hello" {
		t.Errorf("the name is %q with the error %v", name, err)
	}

	if err := gomodule.CheckLibraries(root, "the port kind readFile", "one.test/a", "two.test/b"); err != nil {
		t.Errorf("a required library is refused: %v", err)
	}

	want := "the port kind readFile needs the library three.test/c, and go.mod does not require it, run go get three.test/c\n" +
		"the port kind readFile needs the library four.test/d, and go.mod does not require it, run go get four.test/d"
	if err := gomodule.CheckLibraries(root, "the port kind readFile", "three.test/c", "one.test/a", "four.test/d"); err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}
