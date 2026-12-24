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
	"hash/fnv"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	directory = "build/cargo-tests"
	limit     = 12 << 30
	places    = 4
	pause     = 10 * time.Millisecond
)

var (
	lock       sync.Mutex
	shared     string
	stage      *jobs
	taken      = map[string]*slot{}
	configured = map[string]bool{}
)

func ShareLibraries(t testing.TB, root string) {
	t.Helper()

	for {
		shares, err := share(t, root)
		if err != nil {
			t.Fatalf("sharing the compiled libraries with %s: %v", root, err)
		}

		if shares {
			return
		}

		time.Sleep(pause)
	}
}

func share(t testing.TB, root string) (bool, error) {
	lock.Lock()
	defer lock.Unlock()

	if configured[root] {
		return true, nil
	}

	if err := prepare(); err != nil {
		return false, fmt.Errorf("preparing the build directory: %w", err)
	}

	place, err := slotOf(t)
	if place == nil || err != nil {
		return false, err
	}

	place.crates++
	configured[root] = true

	return true, configure(root, place.path, fmt.Sprintf("%s %d", t.Name(), place.crates))
}

func prepare() error {
	if shared != "" {
		return nil
	}

	for _, variable := range []string{"CARGO_TARGET_DIR", "CARGO_BUILD_TARGET_DIR", "CARGO_BUILD_BUILD_DIR"} {
		if err := os.Unsetenv(variable); err != nil {
			return err
		}
	}

	here, err := os.Getwd()
	if err != nil {
		return err
	}

	repository := here
	for {
		if _, err := os.Stat(filepath.Join(repository, "go.mod")); err == nil {
			break
		}

		if repository == filepath.Dir(repository) {
			return fmt.Errorf("no directory above %q holds a go.mod", here)
		}

		repository = filepath.Dir(repository)
	}

	found := filepath.Join(repository, directory)
	if err := os.MkdirAll(found, 0o755); err != nil {
		return err
	}

	if err := removeOldest(found, limit); err != nil {
		return err
	}

	relative, err := filepath.Rel(repository, here)
	if err != nil {
		return err
	}

	if stage, err = joinJobs(found, runtime.NumCPU()); err != nil {
		return err
	}

	if err := os.Setenv("CARGO_MAKEFLAGS", "-j --jobserver-auth=fifo:"+filepath.Join(found, "jobs")); err != nil {
		return err
	}

	shared = filepath.Join(found, strings.ReplaceAll(filepath.ToSlash(relative), "/", "-"))

	return nil
}

func configure(root, build, crate string) error {
	place := fnv.New32a()
	_, _ = place.Write([]byte(crate))

	units := strconv.FormatUint(uint64(place.Sum32()|1), 10)
	config := "[build]\nbuild-dir = " + strconv.Quote(build) + "\ntarget-dir = \"target\"\nincremental = false\n\n" +
		"[profile.dev]\ndebug = false\ncodegen-units = " + units + "\n\n" +
		"[profile.dev.build-override]\ncodegen-units = " + units + "\n\n" +
		"[profile.dev.package.\"*\"]\ncodegen-units = 256\n"

	if err := os.MkdirAll(filepath.Join(root, ".cargo"), 0o755); err != nil {
		return err
	}

	now := time.Now()

	return errors.Join(
		os.MkdirAll(build, 0o755),
		os.Chtimes(build, now, now),
		os.WriteFile(filepath.Join(root, ".cargo", "config.toml"), []byte(config), 0o644),
	)
}
