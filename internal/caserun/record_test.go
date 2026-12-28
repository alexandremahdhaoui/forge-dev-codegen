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

package caserun

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestARecordThatNoGeneratedProgramReadsIsDamaged(t *testing.T) {
	place := `{"root":"/tmp","name":"gone"}`

	for name, text := range map[string]string{
		"a text after the document":   `{"version":1,"files":[]} more`,
		"a missing list":              `{"version":1}`,
		"a list that is null":         `{"version":1,"files":null}`,
		"a missing checksum":          `{"version":1,"files":[{"place":` + place + `,"owner":""}]}`,
		"a checksum that is null":     `{"version":1,"files":[{"place":` + place + `,"checksum":null,"owner":""}]}`,
		"a missing owner":             `{"version":1,"files":[{"place":` + place + `,"checksum":""}]}`,
		"a missing place":             `{"version":1,"files":[{"checksum":"0600 0","owner":""}]}`,
		"a key in upper case":         `{"VERSION":1,"files":[]}`,
		"an unknown key":              `{"version":1,"files":[],"more":1}`,
		"an unknown key of a file":    `{"version":1,"files":[{"place":` + place + `,"checksum":"","owner":"","more":1}]}`,
		"a key that is there twice":   `{"version":1,"version":1,"files":[]}`,
		"a byte that is no text":      "{\"version\":1,\"files\":[{\"place\":{\"root\":\"/tmp\",\"name\":\"\xff\"},\"checksum\":\"\",\"owner\":\"\"}]}",
		"a relative root":             `{"version":1,"files":[{"place":{"root":"tmp","name":"gone"},"checksum":"","owner":""}]}`,
		"a name above the root":       `{"version":1,"files":[{"place":{"root":"/tmp","name":"../gone"},"checksum":"","owner":""}]}`,
		"a way back inside of a name": `{"version":1,"files":[{"place":{"root":"/tmp","name":"a/../gone"},"checksum":"","owner":""}]}`,
		"an absolute name":            `{"version":1,"files":[{"place":{"root":"/tmp","name":"/gone"},"checksum":"","owner":""}]}`,
		"an empty name":               `{"version":1,"files":[{"place":{"root":"/tmp","name":""},"checksum":"","owner":""}]}`,
		"the root as a name":          `{"version":1,"files":[{"place":{"root":"/tmp","name":"."},"checksum":"","owner":""}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			differing, err := filesThatDifferFromTheRecord(written(t, text))
			if err == nil || !strings.HasPrefix(err.Error(), "the record is damaged: ") {
				t.Errorf("got the files %q and the error %v", differing, err)
			}
		})
	}
}

func TestARecordAgreesOnlyWithTheSameModeAndTheSameContent(t *testing.T) {
	root := t.TempDir()
	file, directory := filepath.Join(root, "a"), filepath.Join(root, "b")

	if err := os.WriteFile(file, []byte("tea"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(directory)
	if err != nil {
		t.Fatal(err)
	}

	held, _ := info.Sys().(*syscall.Stat_t)

	for name, test := range map[string]struct {
		file, checksum string
		agrees         bool
	}{
		"the same file":                     {"a", fmt.Sprintf("0600 %x", sha256.Sum256([]byte("tea"))), true},
		"another content":                   {"a", fmt.Sprintf("0600 %x", sha256.Sum256([]byte("coffee"))), false},
		"another mode":                      {"a", fmt.Sprintf("0644 %x", sha256.Sum256([]byte("tea"))), false},
		"the same directory":                {"b", fmt.Sprintf("inode %d", held.Ino), true},
		"another directory":                 {"b", "inode 0", false},
		"a missing file":                    {"c", "0600 0", false},
		"a missing file without a checksum": {"c", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			record := written(t, fmt.Sprintf(`{"files":[{"checksum":%q,"owner":"first list","place":{"name":%q,"root":%q}}],"version":1}`, test.checksum, test.file, root))

			differing, err := filesThatDifferFromTheRecord(record)
			if err != nil {
				t.Fatal(err)
			}

			if agrees := len(differing) == 0; agrees != test.agrees {
				t.Errorf("the files that differ are %q", differing)
			}
		})
	}
}

func written(t *testing.T, text string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), recordOfTheWrittenFiles)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}
