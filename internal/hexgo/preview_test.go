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
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
)

const (
	listSetting = `settings:
  listDir:
    type: string
    format: directory
    default: "{homeDir}/lists"
    description: Directory of the lists
types:
`
	portsOfTheDesk = "      - StaySubscribe\n    methods:\n"
	portsWithFiles = "      - StaySubscribe\n      - kind: writeFile\n        spec:\n          directory: listDir\n    methods:\n"
	listMethod     = "      list:\n        input: Stay\n        changes: true\n"
	listCommands   = `  list:
    description: Save a stay and write a list
    parameters:
      - guestId
      - id
      - room
    calls: FrontDesk.list
  preview:
    description: Print the changes of list and change nothing
    preview: list
`
	saveAndList = `package frontdeskcontroller

import (
	"context"

	"example.org/stores/internal/types/runtypes"
	"example.org/stores/internal/types/storestypes"
)

func (c *controller) List(ctx context.Context, ports Ports, input storestypes.Stay, changes *runtypes.FrontDeskChanges) error {
	if err := ports.StayStore.Put(ctx, input); err != nil {
		return err
	}

	changes.WriteFileInListDir(runtypes.WriteFile{Path: "list.txt", Mode: 0o644, Content: []byte(input.Id)})

	return nil
}
`
)

func TestAPreviewSavesNoRowOfAStore(t *testing.T) {
	t.Parallel()

	root := copyOfTheStores(t)
	goprogramtest.Change(t, root, "controllers.yaml", "types:\n", listSetting)
	goprogramtest.Change(t, root, "controllers.yaml", portsOfTheDesk, portsWithFiles)
	goprogramtest.Change(t, root, "controllers.yaml", bookMethod, bookMethod+"      find:\n        answer: Stay\n"+listMethod)
	goprogramtest.Change(t, root, "internal/driver/clidriver/cli.yaml", "parameters:\n", "parameters:\n  id:\n    type: string\n    description: Id of the stay\n")
	goprogramtest.Change(t, root, "internal/driver/clidriver/cli.yaml", bookCommand, bookCommand+findCommand+listCommands)
	goprogramtest.Write(t, root, "internal/controller/frontdeskcontroller/find.go", findStay)
	goprogramtest.Write(t, root, "internal/controller/frontdeskcontroller/list.go", saveAndList)
	goprogramtest.Build(t, root)

	bin, home := filepath.Join(t.TempDir(), "stores"), t.TempDir()
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/stores")

	database := "--hotel-storage-sqlite-path=" + home + "/hotel.db"
	stay := []string{"--guest-id=ada", "--id=ada-101", "--room=101"}

	expect := func(want string, words ...string) {
		t.Helper()

		if stdout, stderr, code := play(t, bin, home, "", append(words, database)...); code != 0 || !strings.Contains(stdout, want) {
			t.Errorf("%v gives %d and misses %q\n%s%s", words, code, want, stdout, stderr)
		}
	}

	expect("list.txt", append([]string{"preview"}, stay...)...)
	expect(" stays in \n", "find")
	expect("Done", append([]string{"list", "--force"}, stay...)...)
	expect("ada stays in 101\n", "find")
}
