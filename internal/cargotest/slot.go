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
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

type slot struct {
	path   string
	crates int
}

func slotOf(t testing.TB) (*slot, error) {
	for holder, place := range taken {
		if holder == t.Name() || strings.HasPrefix(t.Name(), holder+"/") {
			return place, nil
		}
	}

	compiled, err := filepath.Glob(shared + "-[0-9]")
	if err != nil {
		return nil, err
	}

	if len(compiled) == 0 {
		compiled = []string{shared + "-0"}
	}

	for _, path := range compiled {
		file, err := lockOf(path)
		if err != nil {
			return nil, err
		}

		if file == nil {
			continue
		}

		if err := fillMissing(shared, path); err != nil {
			return nil, errors.Join(err, unlock(file))
		}

		place := &slot{path: path}
		taken[t.Name()] = place

		t.Cleanup(func() {
			lock.Lock()
			defer lock.Unlock()

			delete(taken, t.Name())

			if err := unlock(file); err != nil {
				t.Errorf("giving %s back: %v", path, err)
			}
		})

		return place, nil
	}

	return nil, nil
}

func fillMissing(prefix, compiled string) error {
	entries, err := os.ReadDir(compiled)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return err
	}

	for number := range places {
		place := prefix + "-" + strconv.Itoa(number)
		if _, err := os.Stat(place); err == nil {
			continue
		}

		unfinished := place + ".unfinished"
		if err := errors.Join(os.RemoveAll(unfinished), os.Mkdir(unfinished, 0o755)); err != nil {
			return err
		}

		for _, entry := range entries {
			if entry.Name() == "tmp" {
				continue
			}

			if out, err := exec.Command("cp", "-a", filepath.Join(compiled, entry.Name()), unfinished).CombinedOutput(); err != nil {
				return fmt.Errorf("copying the compiled libraries of %s: %w: %s", compiled, err, out)
			}
		}

		if err := os.Rename(unfinished, place); err != nil {
			return err
		}
	}

	return nil
}

func lockOf(path string) (*os.File, error) {
	file, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}

	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, file.Close()
	}

	if err != nil {
		return nil, errors.Join(err, file.Close())
	}

	return file, nil
}

func unlock(file *os.File) error {
	return errors.Join(syscall.Flock(int(file.Fd()), syscall.LOCK_UN), file.Close())
}

func removeOldest(directory string, limit int64) error {
	type used struct {
		path  string
		bytes int64
		last  time.Time
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}

	var (
		places []used
		total  int64
	)

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		place := used{path: filepath.Join(directory, entry.Name())}
		if info, err := entry.Info(); err == nil {
			place.last = info.ModTime()
		}

		place.bytes = sizeOf(place.path)
		total += place.bytes
		places = append(places, place)
	}

	slices.SortFunc(places, func(a, b used) int { return a.last.Compare(b.last) })

	for _, place := range places {
		if total <= limit {
			return nil
		}

		file, err := lockOf(place.path)
		if err != nil {
			return err
		}

		if file == nil {
			continue
		}

		if err := errors.Join(removeWithReadOnlyDirectories(place.path), unlock(file)); err != nil {
			return err
		}

		total -= place.bytes
	}

	return nil
}

func sizeOf(root string) int64 {
	var bytes int64

	_ = filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			bytes += info.Size()
		}

		return nil
	})

	return bytes
}
