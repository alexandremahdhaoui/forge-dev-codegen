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
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	limit           = 8 << 30
	pause           = 10 * time.Millisecond
	placeOfAProcess = "place-"
)

var (
	stage     *jobs
	libraries = sync.OnceValues(librariesOfTheRepository)
	places    = map[string]string{}
	turns     = map[string]turn{}
	lock      sync.Mutex
)

type turn []*os.File

func init() {
	if err := joinStage(); err != nil {
		fmt.Fprintf(os.Stderr, "joining the jobs of the test stage: %v\n", err)
		os.Exit(1)
	}
}

func ShareLibraries(t testing.TB, root string) {
	t.Helper()

	shared, err := libraries()
	if err != nil {
		t.Fatalf("opening the compiled libraries: %v", err)
	}

	manifests, err := manifestsOf(root)
	if err != nil {
		t.Fatalf("reading the manifests of %s: %v", root, err)
	}

	lock.Lock()
	place := places[root]
	lock.Unlock()

	if place != "" {
		return
	}

	needs, err := shared.wait(t, manifests)
	if err != nil {
		t.Fatalf("waiting for the compiled libraries of %s: %v", root, err)
	}

	place, err = os.MkdirTemp(shared.directory, placeOfAProcess+strconv.Itoa(os.Getpid())+"-")
	if err != nil {
		t.Fatalf("creating the build directory of %s: %v", root, err)
	}

	t.Cleanup(func() {
		lock.Lock()
		delete(places, root)
		lock.Unlock()

		if err := errors.Join(shared.take(root, place, manifests), removeWithReadOnlyDirectories(place)); err != nil {
			t.Errorf("keeping the compiled libraries of %s: %v", root, err)
		}
	})

	if err := errors.Join(shared.lend(place, needs), configure(root, place, needs.Lock)); err != nil {
		t.Fatalf("sharing the compiled libraries with %s: %v", root, err)
	}

	lock.Lock()
	places[root] = place
	lock.Unlock()
}

func KeepLibraries(t testing.TB, root string) {
	t.Helper()

	shared, err := libraries()
	if err != nil {
		t.Fatalf("opening the compiled libraries: %v", err)
	}

	manifests, err := manifestsOf(root)
	if err != nil {
		t.Fatalf("reading the manifests of %s: %v", root, err)
	}

	lock.Lock()
	place := places[root]
	lock.Unlock()

	if err := errors.Join(shared.take(root, place, manifests), endTurnOf(t.Name())); err != nil {
		t.Fatalf("keeping the compiled libraries of %s: %v", root, err)
	}
}

func hasTurn(test string) bool {
	lock.Lock()
	defer lock.Unlock()

	for holder := range turns {
		if holder == test || strings.HasPrefix(test, holder+"/") {
			return true
		}
	}

	return false
}

func endTurnOf(test string) error {
	lock.Lock()
	defer lock.Unlock()

	turn := turns[test]
	delete(turns, test)

	return turn.end()
}

func (t turn) end() error {
	var failures []error

	for _, held := range t {
		failures = append(failures, unlock(held))
	}

	return errors.Join(failures...)
}

func (s *store) turnFor(manifests string) (turn, error) {
	alone, err := lockOf(filepath.Join(s.directory, "turn-for-"+manifests))
	if alone == nil || err != nil {
		return nil, err
	}

	for number := range max(1, runtime.NumCPU()/4) {
		held, err := lockOf(filepath.Join(s.directory, "turn-"+strconv.Itoa(number)))
		if err != nil {
			return nil, errors.Join(err, unlock(alone))
		}

		if held != nil {
			return turn{alone, held}, nil
		}
	}

	return nil, unlock(alone)
}

func (s *store) wait(t testing.TB, manifests string) (crateNeeds, error) {
	for {
		needs, known, err := s.needsOf(manifests)
		if known || err != nil {
			return needs, err
		}

		if hasTurn(t.Name()) {
			return s.everything()
		}

		turn, err := s.turnFor(manifests)
		if err != nil {
			return needs, err
		}

		if turn == nil {
			time.Sleep(pause)

			continue
		}

		if needs, known, err := s.needsOf(manifests); known || err != nil {
			return needs, errors.Join(err, turn.end())
		}

		lock.Lock()
		turns[t.Name()] = turn
		lock.Unlock()

		t.Cleanup(func() {
			if err := endTurnOf(t.Name()); err != nil {
				t.Errorf("ending the turn of this test: %v", err)
			}
		})

		return s.everything()
	}
}

func unlock(file *os.File) error {
	return errors.Join(syscall.Flock(int(file.Fd()), syscall.LOCK_UN), file.Close())
}

func lockOf(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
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

func manifestsOf(root string) (string, error) {
	content := sha256.New()

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() && entry.Name() == "target" {
			return fs.SkipDir
		}

		if entry.Name() != "Cargo.toml" {
			return nil
		}

		manifest, err := os.ReadFile(path)
		_, _ = content.Write(manifest)

		return err
	})

	return fmt.Sprintf("%x", content.Sum(nil)), err
}

func repository() (string, error) {
	here, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for directory := here; ; directory = filepath.Dir(directory) {
		if _, err := os.Stat(filepath.Join(directory, "go.mod")); err == nil {
			return directory, nil
		}

		if directory == filepath.Dir(directory) {
			return "", fmt.Errorf("no directory above %q holds a go.mod", here)
		}
	}
}

func joinStage() error {
	cargo, err := exec.LookPath("cargo")
	if err != nil {
		return nil
	}

	root, err := repository()
	if err != nil {
		return err
	}

	directory := filepath.Join(root, "build", "cargo-jobs")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}

	if stage, err = joinJobs(directory, runtime.NumCPU()); err != nil {
		return err
	}

	bin, err := writeGate(directory, cargo)
	if err != nil {
		return fmt.Errorf("writing the gate before cargo: %w", err)
	}

	return errors.Join(
		os.Setenv("CARGO_MAKEFLAGS", "-j --jobserver-auth=fifo:"+filepath.Join(directory, "jobs")),
		os.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH")),
	)
}

func librariesOfTheRepository() (*store, error) {
	for _, variable := range []string{"CARGO_TARGET_DIR", "CARGO_BUILD_TARGET_DIR", "CARGO_BUILD_BUILD_DIR"} {
		if err := os.Unsetenv(variable); err != nil {
			return nil, err
		}
	}

	root, err := repository()
	if err != nil {
		return nil, err
	}

	opened, err := openStore(filepath.Join(root, "build", "cargo-tests"), limit)
	if err != nil {
		return nil, err
	}

	return opened, removeDirectoriesOfEndedTests(opened.directory, placeOfAProcess)
}

func configure(root, place, versions string) error {
	file := filepath.Join(root, "Cargo.lock")
	if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) && versions != "" {
		if err := os.WriteFile(file, []byte(versions), 0o644); err != nil {
			return err
		}
	}

	config := "[build]\nbuild-dir = " + strconv.Quote(place) + "\ntarget-dir = \"target\"\nincremental = false\n\n" +
		"[profile.dev]\ndebug = false\n\n[profile.dev.package.\"*\"]\ncodegen-units = 256\n"

	if err := os.MkdirAll(filepath.Join(root, ".cargo"), 0o755); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(root, ".cargo", "config.toml"), []byte(config), 0o644)
}
