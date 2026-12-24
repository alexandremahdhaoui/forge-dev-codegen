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
	crates    = map[string]*crate{}
	turns     = map[string]*os.File{}
	lock      sync.Mutex
)

func init() {
	if err := joinStage(); err != nil {
		fmt.Fprintf(os.Stderr, "joining the jobs of the test stage: %v\n", err)
		os.Exit(1)
	}
}

type crate struct {
	place    string
	needs    string
	commands map[string]bool
}

func ShareLibraries(t testing.TB, root, command string) {
	t.Helper()

	shared, err := libraries()
	if err != nil {
		t.Fatalf("opening the compiled libraries: %v", err)
	}

	lock.Lock()
	known := crates[root]
	ready := known != nil && known.commands[command]
	lock.Unlock()

	if ready {
		return
	}

	if known != nil {
		KeepLibraries(t, root)
	} else {
		known = newCrate(t, shared, root)
	}

	manifests, dependencies, err := manifestsOf(root)
	if err != nil {
		t.Fatalf("reading the manifests of %s: %v", root, err)
	}

	needs, err := shared.wait(t, manifests, command, dependencies)
	if err != nil {
		t.Fatalf("waiting for the compiled libraries of %s: %v", root, err)
	}

	if err := errors.Join(shared.lend(known.place, needs), configure(root, known.place, needs.Lock)); err != nil {
		t.Fatalf("sharing the compiled libraries with %s: %v", root, err)
	}

	lock.Lock()
	known.needs = needsOf(manifests, command)
	known.commands[command] = true
	lock.Unlock()
}

func newCrate(t testing.TB, shared *store, root string) *crate {
	t.Helper()

	place, err := os.MkdirTemp(shared.directory, placeOfAProcess+strconv.Itoa(os.Getpid())+"-")
	if err != nil {
		t.Fatalf("creating the build directory of %s: %v", root, err)
	}

	created := &crate{place: place, commands: map[string]bool{}}

	lock.Lock()
	crates[root] = created
	lock.Unlock()

	t.Cleanup(func() {
		lock.Lock()
		delete(crates, root)
		lock.Unlock()

		var failure error
		if created.needs != "" {
			failure = shared.take(root, place, created.needs)
		}

		if err := errors.Join(failure, removeWithReadOnlyDirectories(place)); err != nil {
			t.Errorf("keeping the compiled libraries of %s: %v", root, err)
		}
	})

	return created
}

func KeepLibraries(t testing.TB, root string) {
	t.Helper()

	shared, err := libraries()
	if err != nil {
		t.Fatalf("opening the compiled libraries: %v", err)
	}

	lock.Lock()
	known := crates[root]
	lock.Unlock()

	if known == nil {
		t.Fatalf("no cargo command of this test used %s", root)
	}

	if err := errors.Join(shared.take(root, known.place, known.needs), endTurnOf(t.Name())); err != nil {
		t.Fatalf("keeping the compiled libraries of %s: %v", root, err)
	}
}

func needsOf(manifests, command string) string {
	return manifests + "-" + command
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

	if turn == nil {
		return nil
	}

	return unlock(turn)
}

func (s *store) turnFor(manifests string, during time.Duration) (*os.File, error) {
	alone, err := lockOf(filepath.Join(s.directory, "turn-for-"+manifests))
	if alone == nil || err != nil {
		return nil, err
	}

	if idle, err := s.coresStayIdle(during); !idle || err != nil {
		return nil, errors.Join(err, unlock(alone))
	}

	return alone, nil
}

func (s *store) coresStayIdle(during time.Duration) (bool, error) {
	if during == 0 {
		return s.idle(during)
	}

	watch, err := lockOf(filepath.Join(s.directory, "turn-of-the-next-idle-cores"))
	if watch == nil || err != nil {
		return false, err
	}

	idle, err := s.idle(during)

	return idle, errors.Join(err, unlock(watch))
}

func (s *store) wait(t testing.TB, manifests, command string, dependencies []string) (crateNeeds, error) {
	name := needsOf(manifests, command)

	for {
		needs, known, err := s.needsOf(name)
		if known || err != nil {
			return needs, err
		}

		if hasTurn(t.Name()) {
			return s.everything(manifests)
		}

		held, err := s.holdsLibraries(dependencies, command)
		if err != nil {
			return needs, err
		}

		during := time.Second
		if held {
			during = 0
		}

		turn, err := s.turnFor(name, during)
		if err != nil {
			return needs, err
		}

		if turn == nil {
			time.Sleep(5 * pause)

			continue
		}

		if needs, known, err := s.needsOf(name); known || err != nil {
			return needs, errors.Join(err, unlock(turn))
		}

		lock.Lock()
		turns[t.Name()] = turn
		lock.Unlock()

		t.Cleanup(func() {
			if err := endTurnOf(t.Name()); err != nil {
				t.Errorf("ending the turn of this test: %v", err)
			}
		})

		return s.everything(manifests)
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

func manifestsOf(root string) (string, []string, error) {
	var dependencies []string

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
		dependencies = append(dependencies, dependenciesOf(string(manifest))...)

		return err
	})

	return fmt.Sprintf("%x", content.Sum(nil)), dependencies, err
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

	rustc, err := exec.LookPath("rustc")
	if err != nil {
		return fmt.Errorf("finding the compiler of %s: %w", cargo, err)
	}

	jobs := filepath.Join(directory, "jobs")
	bin := filepath.Join(directory, "bin")
	wrapper := filepath.Join(directory, "rustc-without-the-place")

	if err := errors.Join(
		writeProgram(filepath.Join(bin, "cargo"), gateBefore(cargo, jobs)),
		writeProgram(filepath.Join(bin, "rustc"), gateBefore(rustc, jobs)),
		writeProgram(wrapper, rustcWithoutThePlace),
	); err != nil {
		return fmt.Errorf("writing the programs before cargo and rustc: %w", err)
	}

	return errors.Join(
		os.Setenv("CARGO_MAKEFLAGS", "-j --jobserver-auth=fifo:"+jobs),
		os.Setenv("RUSTC_WRAPPER", wrapper),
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

	if stage != nil {
		opened.idle = func(during time.Duration) (bool, error) {
			return stage.stayUnused(max(1, runtime.NumCPU()/4), during)
		}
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
