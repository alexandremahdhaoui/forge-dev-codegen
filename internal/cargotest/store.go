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
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	hashOfAUnit    = regexp.MustCompile(`-([0-9a-f]{16})(\.|$)`)
	nameOfAPackage = regexp.MustCompile(`(?m)^name = "([^"]+)"$`)
	keyOfALine     = regexp.MustCompile(`(?m)^"?([\w-]+)`)
)

type store struct {
	directory string
	compiled  time.Time
	users     *os.File
	idle      func(during time.Duration) (bool, error)
	reading   sync.Mutex
	held      map[string]map[string]bool
}

func (s *store) close() error {
	return unlock(s.users)
}

type crateNeeds struct {
	Libraries []string
	Areas     []string
	Lock      string
}

func openStore(directory string, limit int64) (*store, error) {
	opened := &store{directory: directory, held: map[string]map[string]bool{}}

	if err := os.MkdirAll(directory, 0o755); err != nil {
		return nil, err
	}

	return opened, opened.locked(syscall.LOCK_EX, func() error {
		users, err := os.OpenFile(filepath.Join(directory, "users"), os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			return err
		}

		opened.users = users
		alone := syscall.Flock(int(users.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil

		if err := syscall.Flock(int(users.Fd()), syscall.LOCK_SH); err != nil {
			return err
		}

		if alone && sizeOf(filepath.Join(directory, "units")) > limit {
			for _, part := range []string{"units", "needs", "compiled"} {
				if err := os.RemoveAll(filepath.Join(directory, part)); err != nil {
					return err
				}
			}
		}

		for _, part := range []string{"units", "needs"} {
			if err := os.MkdirAll(filepath.Join(directory, part), 0o755); err != nil {
				return err
			}
		}

		mark, err := os.OpenFile(filepath.Join(directory, "compiled"), os.O_CREATE|os.O_RDONLY, 0o644)
		if err != nil {
			return err
		}

		info, err := mark.Stat()
		if err == nil {
			opened.compiled = info.ModTime()
		}

		return errors.Join(err, mark.Close())
	})
}

func (s *store) locked(kind int, work func() error) error {
	file, err := os.OpenFile(filepath.Join(s.directory, "lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}

	if err := syscall.Flock(int(file.Fd()), kind); err != nil {
		return errors.Join(err, file.Close())
	}

	return errors.Join(work(), unlock(file))
}

func (s *store) needsOf(name string) (crateNeeds, bool, error) {
	var needs crateNeeds

	content, err := os.ReadFile(filepath.Join(s.directory, "needs", name))
	if errors.Is(err, fs.ErrNotExist) {
		return needs, false, nil
	}

	if err != nil {
		return needs, false, err
	}

	return needs, true, json.Unmarshal(content, &needs)
}

func (s *store) holdsLibraries(names []string, command string) (bool, error) {
	entries, err := os.ReadDir(filepath.Join(s.directory, "needs"))
	if err != nil {
		return false, err
	}

	s.reading.Lock()
	defer s.reading.Unlock()

	held := map[string]bool{}

	for _, entry := range entries {
		if _, kind, _ := strings.Cut(entry.Name(), "-"); kind != command {
			continue
		}

		if s.held[entry.Name()] == nil {
			needs, _, err := s.needsOf(entry.Name())
			if err != nil {
				return false, err
			}

			s.held[entry.Name()] = map[string]bool{}
			for _, library := range needs.Libraries {
				s.held[entry.Name()][library] = true
			}
		}

		maps.Copy(held, s.held[entry.Name()])
	}

	return !slices.ContainsFunc(names, func(name string) bool { return !held[name] }), nil
}

func dependenciesOf(manifests string) []string {
	var names []string

	for _, section := range strings.Split("\n"+manifests, "\n[")[1:] {
		header, lines, _ := strings.Cut(section, "]\n")

		_, name, isOne := strings.Cut(header, "dependencies")
		if !isOne {
			continue
		}

		if name != "" {
			names = append(names, strings.Trim(name, `."`))

			continue
		}

		for _, key := range keyOfALine.FindAllStringSubmatch(lines, -1) {
			names = append(names, key[1])
		}
	}

	return names
}

func (s *store) everything(manifests string) (crateNeeds, error) {
	needs := crateNeeds{Areas: []string{"debug"}}

	entries, err := os.ReadDir(filepath.Join(s.directory, "needs"))
	if err != nil {
		return needs, err
	}

	for _, entry := range entries {
		known, _, err := s.needsOf(entry.Name())
		if err != nil {
			return needs, err
		}

		needs.Areas = append(needs.Areas, known.Areas...)
		needs.Libraries = append(needs.Libraries, known.Libraries...)

		if strings.HasPrefix(entry.Name(), needsOf(manifests, "")) {
			needs.Lock = known.Lock
		}
	}

	slices.Sort(needs.Areas)
	needs.Areas = slices.Compact(needs.Areas)

	return needs, nil
}

func (s *store) lend(place string, needs crateNeeds) error {
	return s.locked(syscall.LOCK_SH, func() error {
		units, err := os.ReadDir(filepath.Join(s.directory, "units"))
		if err != nil {
			return err
		}

		needed := map[string]bool{}
		for _, library := range needs.Libraries {
			needed[library] = true
		}

		for _, area := range needs.Areas {
			for _, part := range []string{".fingerprint", "build", "deps"} {
				if err := os.MkdirAll(filepath.Join(place, area, part), 0o755); err != nil {
					return err
				}
			}

			for _, unit := range units {
				if !needed[packageOf(unit.Name())] {
					continue
				}

				if _, err := os.Stat(filepath.Join(place, area, ".fingerprint", unit.Name())); err == nil {
					continue
				}

				if err := s.copyUnit(filepath.Join(s.directory, "units", unit.Name()), filepath.Join(place, area)); err != nil {
					return err
				}
			}
		}

		return nil
	})
}

func (s *store) copyUnit(from, to string) error {
	return filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		relative, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}

		if entry.IsDir() {
			return os.MkdirAll(filepath.Join(to, relative), 0o755)
		}

		return s.share(path, filepath.Join(to, relative))
	})
}

func (s *store) share(from, to string) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}

	if info.Mode().Type() == fs.ModeSymlink {
		target, err := os.Readlink(from)
		if err != nil {
			return err
		}

		return os.Symlink(target, to)
	}

	if compilerReplaces(from, info) {
		return errors.Join(os.Link(from, to), os.Chtimes(to, s.compiled, s.compiled))
	}

	source, err := os.Open(from)
	if err != nil {
		return err
	}

	copied, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return errors.Join(err, source.Close())
	}

	_, err = io.Copy(copied, source)

	return errors.Join(err, copied.Close(), source.Close(),
		os.Chtimes(from, s.compiled, s.compiled), os.Chtimes(to, s.compiled, s.compiled))
}

func compilerReplaces(path string, info fs.FileInfo) bool {
	return info.Mode()&0o111 != 0 || slices.Contains([]string{".rlib", ".rmeta", ".so"}, filepath.Ext(path))
}

func (s *store) take(root, place, manifests string) error {
	versions, err := os.ReadFile(filepath.Join(root, "Cargo.lock"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return err
	}

	own, libraries := packagesOf(string(versions))

	fingerprints, err := fingerprintsBelow(place)
	if err != nil {
		return err
	}

	if complete, err := s.isComplete(fingerprints, own, manifests); complete || err != nil {
		return err
	}

	return s.locked(syscall.LOCK_EX, func() error {
		needs := crateNeeds{Libraries: slices.Sorted(maps.Keys(libraries)), Lock: string(versions)}

		for _, directory := range fingerprints {
			area := filepath.Dir(directory)

			relative, err := filepath.Rel(place, area)
			if err != nil {
				return err
			}

			needs.Areas = append(needs.Areas, relative)

			if err := s.takeArea(area, own); err != nil {
				return err
			}
		}

		content, err := json.Marshal(needs)
		if err != nil {
			return err
		}

		unfinished := filepath.Join(s.directory, "unfinished-needs")

		return errors.Join(
			os.WriteFile(unfinished, content, 0o644),
			os.Rename(unfinished, filepath.Join(s.directory, "needs", manifests)),
		)
	})
}

func (s *store) isComplete(fingerprints []string, own map[string]bool, manifests string) (bool, error) {
	if _, known, err := s.needsOf(manifests); !known || err != nil {
		return false, err
	}

	stored, err := os.ReadDir(filepath.Join(s.directory, "units"))
	if err != nil {
		return false, err
	}

	kept := map[string]bool{}
	for _, unit := range stored {
		kept[unit.Name()] = true
	}

	for _, directory := range fingerprints {
		units, err := os.ReadDir(directory)
		if err != nil {
			return false, err
		}

		for _, unit := range units {
			if !kept[unit.Name()] && !own[packageOf(unit.Name())] {
				return false, nil
			}
		}
	}

	return true, nil
}

func fingerprintsBelow(place string) ([]string, error) {
	plain, err := filepath.Glob(filepath.Join(place, "*", ".fingerprint"))
	if err != nil {
		return nil, err
	}

	layers, err := filepath.Glob(filepath.Join(place, "layer-check", "*", "*", ".fingerprint"))

	return append(plain, layers...), err
}

type unit struct {
	name         string
	artifacts    []string
	finished     bool
	fingerprints []uint64
	dependencies []uint64
}

func (u unit) isOrNeedsOneOf(foreign map[uint64]bool) bool {
	isForeign := func(fingerprint uint64) bool { return foreign[fingerprint] }

	return slices.ContainsFunc(u.fingerprints, isForeign) || slices.ContainsFunc(u.dependencies, isForeign)
}

func unitsOf(area string) ([]unit, error) {
	directories, err := os.ReadDir(filepath.Join(area, ".fingerprint"))
	if err != nil {
		return nil, err
	}

	artifacts, err := os.ReadDir(filepath.Join(area, "deps"))
	if err != nil {
		return nil, err
	}

	files := map[string][]string{}

	for _, artifact := range artifacts {
		if found := hashOfAUnit.FindStringSubmatch(artifact.Name()); found != nil {
			files[found[1]] = append(files[found[1]], artifact.Name())
		}
	}

	var units []unit

	for _, directory := range directories {
		name := directory.Name()

		read, err := readUnit(filepath.Join(area, ".fingerprint", name))
		if err != nil {
			return nil, fmt.Errorf("reading the unit %s: %w", name, err)
		}

		read.name, read.artifacts = name, files[name[max(0, len(name)-16):]]
		units = append(units, read)
	}

	return units, nil
}

func readUnit(directory string) (unit, error) {
	var read unit

	descriptions, err := filepath.Glob(filepath.Join(directory, "*.json"))
	if err != nil {
		return read, err
	}

	read.finished = len(descriptions) > 0

	for _, description := range descriptions {
		fingerprint, err := os.ReadFile(strings.TrimSuffix(description, ".json"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return read, err
		}

		content, err := os.ReadFile(description)
		if err != nil {
			return read, err
		}

		var described struct {
			Deps [][]json.RawMessage `json:"deps"`
		}

		number, broken := hex.DecodeString(string(fingerprint))
		if broken != nil || len(number) != 8 || json.Unmarshal(content, &described) != nil {
			read.finished = false

			continue
		}

		read.fingerprints = append(read.fingerprints, binary.LittleEndian.Uint64(number))

		for _, dependency := range described.Deps {
			needed, err := strconv.ParseUint(string(dependency[len(dependency)-1]), 10, 64)
			if err != nil {
				return read, fmt.Errorf("reading a dependency in %s: %w", description, err)
			}

			read.dependencies = append(read.dependencies, needed)
		}
	}

	return read, nil
}

func (s *store) takeArea(area string, own map[string]bool) error {
	units, err := unitsOf(area)
	if err != nil {
		return err
	}

	foreign := map[uint64]bool{}
	kept := map[string]bool{}

	for _, unit := range units {
		held, same, err := s.holds(area, unit)
		if err != nil {
			return err
		}

		kept[unit.name] = held

		if held && !same || !unit.finished || own[packageOf(unit.name)] {
			for _, fingerprint := range unit.fingerprints {
				foreign[fingerprint] = true
			}
		}
	}

	for before := -1; before != len(foreign); {
		before = len(foreign)

		for _, unit := range units {
			if !unit.isOrNeedsOneOf(foreign) {
				continue
			}

			for _, fingerprint := range unit.fingerprints {
				foreign[fingerprint] = true
			}
		}
	}

	for _, unit := range units {
		if kept[unit.name] || !unit.finished || unit.isOrNeedsOneOf(foreign) {
			continue
		}

		if err := s.takeUnit(area, unit.name, unit.artifacts); err != nil {
			return err
		}
	}

	return nil
}

func (s *store) holds(area string, unit unit) (held, same bool, err error) {
	directory := filepath.Join(s.directory, "units", unit.name)
	if _, err := os.Stat(directory); errors.Is(err, fs.ErrNotExist) {
		return false, false, nil
	} else if err != nil {
		return false, false, err
	}

	for _, artifact := range unit.artifacts {
		if filepath.Ext(artifact) == ".d" {
			continue
		}

		same, err := sameContent(filepath.Join(area, "deps", artifact), filepath.Join(directory, "deps", artifact))
		if !same || err != nil {
			return true, false, err
		}
	}

	return true, true, nil
}

func sameContent(compiled, stored string) (bool, error) {
	one, err := os.Stat(compiled)
	if err != nil {
		return false, err
	}

	other, err := os.Stat(stored)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	if os.SameFile(one, other) {
		return true, nil
	}

	if one.Size() != other.Size() {
		return false, nil
	}

	content, err := os.ReadFile(compiled)
	if err != nil {
		return false, err
	}

	kept, err := os.ReadFile(stored)

	return bytes.Equal(content, kept), err
}

func (s *store) takeUnit(area, name string, artifacts []string) error {
	unfinished := filepath.Join(s.directory, "unfinished")
	if err := os.RemoveAll(unfinished); err != nil {
		return err
	}

	for _, part := range []string{".fingerprint", "build"} {
		from := filepath.Join(area, part, name)
		if _, err := os.Stat(from); errors.Is(err, fs.ErrNotExist) {
			continue
		}

		if err := s.copyUnit(from, filepath.Join(unfinished, part, name)); err != nil {
			return err
		}
	}

	if err := os.MkdirAll(filepath.Join(unfinished, "deps"), 0o755); err != nil {
		return err
	}

	for _, artifact := range artifacts {
		if err := s.share(filepath.Join(area, "deps", artifact), filepath.Join(unfinished, "deps", artifact)); err != nil {
			return err
		}
	}

	return os.Rename(unfinished, filepath.Join(s.directory, "units", name))
}

func packageOf(unit string) string {
	return unit[:max(0, len(unit)-17)]
}

func packagesOf(versions string) (own, libraries map[string]bool) {
	own, libraries = map[string]bool{}, map[string]bool{}

	for _, described := range strings.Split(versions, "[[package]]")[1:] {
		name := nameOfAPackage.FindStringSubmatch(described)
		if name == nil {
			continue
		}

		if strings.Contains(described, "\nsource = ") {
			libraries[name[1]] = true
		} else {
			own[name[1]] = true
		}
	}

	return own, libraries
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
