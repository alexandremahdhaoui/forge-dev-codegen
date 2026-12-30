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

package contractadapter_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/types/storestypes"
)

const (
	firstEmail    = "ada.lovelace.with.a.long.name@example.org"
	shortEmail    = "ada@short.example"
	stepOfAChild  = "STEP_OF_THE_CHILD"
	placeOfAChild = "FILE_OF_THE_CHILD"
)

func reachableAt(id, email, street string) storestypes.Visitor {
	reachable := visitor(id)
	reachable.Email, reachable.Address.Street, reachable.EarlierAddresses[0].Street = email, street, street

	return reachable
}

func inAnOwnProgram(t *testing.T, step, path string) string {
	t.Helper()

	command := exec.Command(os.Args[0], "-test.run=^TestAProgramOfTheseTests$")
	command.Env = append(os.Environ(), stepOfAChild+"="+step, placeOfAChild+"="+path)

	var said strings.Builder

	command.Stderr = &said
	if out, err := command.Output(); err != nil {
		t.Fatalf("the program %s: %v\n%s%s", step, err, out, said.String())
	}

	return said.String()
}

func filesWith(t *testing.T, path, text string) string {
	t.Helper()

	found := []string{}

	for _, file := range must[[]string](t)(filepath.Glob(path + "*")) {
		if strings.Contains(string(must[[]byte](t)(os.ReadFile(file))), text) {
			found = append(found, filepath.Base(file))
		}
	}

	return strings.Join(found, " ")
}

func putTheNeighbors(t *testing.T, store storeadapter.VisitorStore) {
	t.Helper()

	for number := range 5 {
		name := "neighbor-" + strconv.Itoa(number)
		done(t, store.Put(t.Context(), reachableAt(name, name+"@example.org", "Rue Basse")))
	}
}

func TestAProgramOfTheseTests(t *testing.T) {
	path := os.Getenv(placeOfAChild)

	switch os.Getenv(stepOfAChild) {
	case "":
		t.Skip("only the other tests start this program")
	case "put":
		store := visitorsAt(t, path)
		done(t, store.Put(t.Context(), reachableAt("visitor-1", firstEmail, street)))
		putTheNeighbors(t, store)
	case "shorten":
		done(t, visitorsAt(t, path).Put(t.Context(), reachableAt("visitor-1", shortEmail, "A")))
	default:
		done(t, visitorsAt(t, path).Delete(t.Context(), "visitor-1"))
	}
}

func TestAChangedAndADeletedTextLeaveTheFilesOfASmallDatabase(t *testing.T) {
	path := freePath(t)

	inAnOwnProgram(t, "put", path)
	same(t, filesWith(t, path, firstEmail), "store.db")
	same(t, filesWith(t, path, street), "store.db")

	inAnOwnProgram(t, "shorten", path)
	same(t, filesWith(t, path, shortEmail), "store.db")
	same(t, filesWith(t, path, "ada.lovelace")+filesWith(t, path, street), "")

	inAnOwnProgram(t, "delete", path)
	same(t, filesWith(t, path, shortEmail), "")

	var waiting int

	done(t, otherProgram(t, path).QueryRow("SELECT count(*) FROM outbox WHERE event ->> 'objectId' = 'visitor-1'").Scan(&waiting))
	same(t, waiting, 3)
}

func TestAFileInWALModeGoesBackToTheRollbackJournalWhenNoOtherProgramHasItOpen(t *testing.T) {
	used, left := freePath(t), freePath(t)
	putTheNeighbors(t, visitorsAt(t, used))

	other := otherProgram(t, used)
	run(t, other, "PRAGMA journal_mode = WAL")
	run(t, other, "SELECT count(*) FROM visitor")
	same(t, inAnOwnProgram(t, "put", used), "the sqlite file "+strconv.Quote(used)+" stays in the journal mode WAL, because another program has it open. Deleted text can stay in the file "+strconv.Quote(used+"-wal")+"\n")

	for _, ending := range []string{"", "-wal"} {
		done(t, os.WriteFile(left+ending, must[[]byte](t)(os.ReadFile(used+ending)), 0o600))
	}

	same(t, filesWith(t, left, firstEmail), "store.db-wal")
	same(t, inAnOwnProgram(t, "delete", left), "switched the sqlite file "+strconv.Quote(left)+" from the journal mode WAL to DELETE, because WAL keeps deleted text in the file "+strconv.Quote(left+"-wal")+"\n")
	same(t, filesWith(t, left, firstEmail), "")
	same(t, filesWith(t, left, "neighbor-1"), "store.db")
	same(t, inAnOwnProgram(t, "shorten", left), "")
}
