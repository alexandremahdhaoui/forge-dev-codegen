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

package restrust_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const program = "testdata/players"

func TestTheProgramAnswersOverHTTPAsItsDocumentsSay(t *testing.T) {
	root := programtest.Copy(t, program)
	addTheDeepestPatterns(t, root)
	programtest.Build(t, root)
	target := t.TempDir()

	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")
	programtest.MustCargo(t, root, target, "test")

	const cause = "ControllerError(Unavailable {"
	if printed := programtest.MustCargo(t, root, target, "test", "--test", "notes", "a_busy_database", "--", "--nocapture"); !strings.Contains(printed, cause) {
		t.Errorf("the server never prints the cause %s of the status 503\n%s", cause, printed)
	}

	programtest.CheckLayers(t, root)
}
