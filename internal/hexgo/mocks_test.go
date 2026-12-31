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

package hexgo_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
)

var mockeryOfTheBuild = regexp.MustCompile(`github\.com/vektra/mockery/v3@\S+`)

func TestTheMocksThatMockeryWritesForAPushAndForAStartedProgramCompile(t *testing.T) {
	t.Parallel()

	const push = "      - kind: gitPush\n        spec:\n          directory: noteDir\n          program: editorProgram\n"

	root := goprogramtest.Copy(t, desk)
	if err := os.RemoveAll(filepath.Join(root, "internal", "mocks")); err != nil {
		t.Fatal(err)
	}

	goprogramtest.Change(t, root, "controllers.yaml", "      - kind: writeFile\n", push+"      - kind: writeFile\n")
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "run", mockeryOfTheBuild.FindString(goprogramtest.Read(t, "../..", "forge.yaml")))
	goprogramtest.Read(t, root, "internal/mocks/runadaptermock/zz_generated.impossible.go")
	goprogramtest.Go(t, root, "build", "./...")
}
