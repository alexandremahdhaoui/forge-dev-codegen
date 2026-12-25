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

package cargotest

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestADirectoryThatIsNoMemoryDiskOrHasTooLittleSpaceIsRefusedByName(t *testing.T) {
	t.Parallel()

	for path, test := range map[string]struct {
		needed uint64
		want   string
	}{
		"/proc":          {0, "/proc is no memory disk"},
		"/no/disk":       {0, `reading the disk of "/no/disk"`},
		memoryDisk:       {1 << 62, memoryDisk + " has "},
		memoryDisk + "/": {0, ""},
	} {
		err := memoryDiskAt(path, test.needed)
		if test.want == "" && err != nil {
			t.Skipf("this machine has no memory disk: %v", err)
		}

		if test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
			t.Errorf("%s gives %v, want %q", path, err, test.want)
		}
	}
}

func TestTheBoxesOfAKilledTestAreRemovedAndTheBoxesOfARunningTestStay(t *testing.T) {
	t.Parallel()

	const beyondEveryProcess = 1 << 30

	disk := t.TempDir()
	killed := filepath.Join(disk, boxes+strconv.Itoa(beyondEveryProcess)+"-1")
	running := filepath.Join(disk, boxes+strconv.Itoa(os.Getpid())+"-1")
	foreign := filepath.Join(disk, boxes+"of-another-program")

	for _, directory := range []string{killed, running, foreign} {
		if err := os.MkdirAll(filepath.Join(directory, "box"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	readOnly := filepath.Join(killed, "box")
	if err := os.WriteFile(filepath.Join(readOnly, "file"), nil, 0o444); err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(readOnly, 0o555); err != nil {
		t.Fatal(err)
	}

	if err := removeDirectoriesOfEndedTests(disk, boxes); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(killed); !os.IsNotExist(err) {
		t.Errorf("the boxes of the killed test are still there: %v", err)
	}

	for _, kept := range []string{running, foreign} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s is gone: %v", kept, err)
		}
	}
}

func TestADirectoryThatAnEndingProgramStillFillsIsLeftForTheNextRun(t *testing.T) {
	t.Parallel()

	disk := t.TempDir()
	box := filepath.Join(disk, boxes+strconv.Itoa(1<<30)+"-1")

	var programs sync.WaitGroup

	for writer := range 4 {
		programs.Go(func() {
			for number := range 1000 {
				_ = os.MkdirAll(filepath.Join(box, strconv.Itoa(writer), strconv.Itoa(number)), 0o755)
			}
		})
	}

	for range 4 {
		programs.Go(func() {
			for range 10 {
				if err := removeDirectoriesOfEndedTests(disk, boxes); err != nil {
					t.Errorf("the next run stops: %v", err)

					return
				}
			}
		})
	}

	programs.Wait()
}
