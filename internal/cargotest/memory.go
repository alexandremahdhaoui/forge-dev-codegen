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

package cargotest

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
)

const (
	memoryDisk     = "/dev/shm"
	memoryType     = 0x01021994
	refusesToStart = 0x8
	neededMemory   = 2 << 30
	boxes          = "cargo-tests-"
)

func BoxesInMemory(t testing.TB, variable string) []string {
	t.Helper()

	if err := memoryDiskAt(memoryDisk, neededMemory); err != nil {
		t.Logf("the boxes of the cases lie in their usual directory on the disk: %v", err)

		return nil
	}

	if err := removeDirectoriesOfEndedTests(memoryDisk, boxes); err != nil {
		t.Fatalf("removing the boxes of an ended test: %v", err)
	}

	box, err := os.MkdirTemp(memoryDisk, boxes+strconv.Itoa(os.Getpid())+"-")
	if err != nil {
		t.Fatalf("creating a directory on the memory disk: %v", err)
	}

	t.Cleanup(func() {
		if err := removeWithReadOnlyDirectories(box); err != nil {
			t.Errorf("removing the boxes of the cases: %v", err)
		}
	})

	return []string{
		"--config", fmt.Sprintf("env.%s.value=%q", variable, box),
		"--config", fmt.Sprintf("env.%s.force=true", variable),
	}
}

func memoryDiskAt(path string, needed uint64) error {
	var disk syscall.Statfs_t
	if err := syscall.Statfs(path, &disk); err != nil {
		return fmt.Errorf("reading the disk of %q: %w", path, err)
	}

	if disk.Type != memoryType {
		return fmt.Errorf("%s is no memory disk", path)
	}

	if disk.Flags&refusesToStart != 0 {
		return fmt.Errorf("no program starts from %s", path)
	}

	if free := disk.Bavail * uint64(disk.Bsize); free < needed {
		return fmt.Errorf("%s has %d free bytes and the boxes need up to %d", path, free, needed)
	}

	return nil
}

func removeWithReadOnlyDirectories(root string) error {
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.IsDir() {
			_ = os.Chmod(path, 0o700)
		}

		return nil
	})

	return os.RemoveAll(root)
}

func removeDirectoriesOfEndedTests(directory, prefix string) error {
	found, err := filepath.Glob(filepath.Join(directory, prefix+"*-*"))
	if err != nil {
		return err
	}

	for _, box := range found {
		var process int
		if _, err := fmt.Sscanf(filepath.Base(box), prefix+"%d-", &process); err != nil {
			continue
		}

		if errors.Is(syscall.Kill(process, 0), syscall.ESRCH) {
			err := removeWithReadOnlyDirectories(box)
			if err != nil && !errors.Is(err, syscall.ENOTEMPTY) && !errors.Is(err, syscall.EBUSY) {
				return err
			}
		}
	}

	return nil
}
