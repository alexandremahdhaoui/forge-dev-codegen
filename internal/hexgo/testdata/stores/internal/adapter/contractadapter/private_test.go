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
	"io/fs"
	"os"
	"testing"

	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/types/storestypes"
)

func modeOf(t *testing.T, path string) fs.FileMode {
	t.Helper()

	return must[fs.FileInfo](t)(os.Stat(path)).Mode().Perm()
}

func openingRefused(t *testing.T, path, cause string) {
	t.Helper()

	_, err := storeadapter.NewProfileStoreSqlite(t.Context(), storeadapter.ProfileStoreSqliteConfig{Path: path}, storeadapter.NewSqliteDatabases())
	refused(t, err, `keeping the sqlite file "`+path+`" private to its owner: `+cause)
}

func TestANewSqliteFileIsReadableOnlyByItsOwner(t *testing.T) {
	path := freePath(t)
	done(t, profilesAt(t, path).Put(t.Context(), kayOne))
	same(t, modeOf(t, path), fs.FileMode(0o600))
}

func TestAnOldSqliteFileAndItsJournalFilesBecomePrivateAndKeepEveryRow(t *testing.T) {
	for mode, suffixes := range map[string][]string{"wal": {"", "-wal", "-shm"}, "persist": {"", "-journal"}} {
		t.Run(mode, func(t *testing.T) {
			path := freePath(t)
			done(t, profilesAt(t, path).Put(t.Context(), kayOne))

			other := otherProgram(t, path)
			run(t, other, "PRAGMA journal_mode = "+mode)
			run(t, other, "INSERT INTO audit VALUES ('now', 'other', 'other', 'put', NULL, NULL)")

			for _, suffix := range suffixes {
				done(t, os.Chmod(path+suffix, 0o644))
			}

			store := profilesAt(t, path)

			for _, suffix := range suffixes {
				if got := modeOf(t, path+suffix); got != 0o600 {
					t.Errorf("the file with the ending %q has the mode %v", suffix, got)
				}
			}

			same(t, must[*storestypes.Profile](t)(store.Get(t.Context(), "account-1")), &kayOne)
		})
	}
}

func TestAStoreInMemoryWritesNoFile(t *testing.T) {
	t.Chdir(t.TempDir())
	done(t, profilesAt(t, ":memory:").Put(t.Context(), kayOne))
	same(t, len(must[[]os.DirEntry](t)(os.ReadDir("."))), 0)
}

func TestAPathWithSignsOfAURIIsOnePlainFile(t *testing.T) {
	path := t.TempDir() + "/50% of a?mode=memory#b ä.db"
	done(t, profilesAt(t, path).Put(t.Context(), kayOne))
	same(t, modeOf(t, path), fs.FileMode(0o600))
	same(t, must[*storestypes.Profile](t)(profilesAt(t, path).Get(t.Context(), "account-1")), &kayOne)
}

func TestAPlaceThatHoldsNoSqliteDatabaseKeepsItsModeAndIsRefusedByName(t *testing.T) {
	directory := t.TempDir()
	short, script, besideADirectory := directory+"/short", directory+"/script", directory+"/beside"

	done(t, os.WriteFile(short, []byte("SQLite"), 0o600))
	done(t, os.WriteFile(script, []byte("#!/bin/sh\necho a script of the user\n"), 0o600))
	done(t, os.Mkdir(besideADirectory+"-journal", 0o700))

	for _, test := range []struct{ path, place, cause string }{
		{directory, directory, "it is no regular file"},
		{short, short, "it is no SQLite database"},
		{script, script, "it is no SQLite database"},
		{besideADirectory, besideADirectory + "-journal", "it is no regular file"},
	} {
		done(t, os.Chmod(test.place, 0o755))
		openingRefused(t, test.path, `"`+test.place+`" keeps its mode, because `+test.cause)
		same(t, modeOf(t, test.place), fs.FileMode(0o755))
	}
}

func TestAPathThatNoPrivateFileCanHaveIsRefusedByName(t *testing.T) {
	missing := t.TempDir() + "/no-directory/profile.db"

	openingRefused(t, "file:profile.db?mode=memory", "the path is a URI, write the plain path of the file")
	openingRefused(t, missing, "open "+missing+": no such file or directory")
}
