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
	"syscall"
	"time"
)

var (
	hashOfAUnit    = regexp.MustCompile(`-([0-9a-f]{16})(\.|$)`)
	hashInANote    = regexp.MustCompile(`(?m)-([0-9a-f]{16})\.[a-z]+$`)
	nameOfAPackage = regexp.MustCompile(`(?m)^name = "([^"]+)"$`)
)

type store struct {
	directory string
	compiled  time.Time
	users     *os.File
	idle      func() (bool, error)
}

func (s *store) close() error {
	return unlock(s.users)
}

type crateNeeds struct {
	Units map[string][]string `json:"usedUnits"`
	Lock  string
}

func (n crateNeeds) with(units map[string][]string) map[string][]string {
	joined := maps.Clone(units)
	for area, known := range n.Units {
		joined[area] = slices.Concat(joined[area], known)
		slices.Sort(joined[area])
		joined[area] = slices.Compact(joined[area])
	}

	return joined
}

func openStore(directory string, limit int64) (*store, error) {
	opened := &store{directory: directory}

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

	err = json.Unmarshal(content, &needs)

	return needs, len(needs.Units) > 0, err
}

func (s *store) everything(manifests, command string) (crateNeeds, error) {
	needs := crateNeeds{Units: map[string][]string{"debug": nil}}

	entries, err := os.ReadDir(filepath.Join(s.directory, "needs"))
	if err != nil {
		return needs, err
	}

	for _, entry := range entries {
		known, _, err := s.needsOf(entry.Name())
		if err != nil {
			return needs, err
		}

		manifestsOfIt, commandOfIt, _ := strings.Cut(entry.Name(), "-")

		if commandOfIt == command {
			for area := range known.Units {
				needs.Units[area] = nil
			}
		}

		if manifestsOfIt == manifests && known.Lock != "" {
			needs.Lock = known.Lock
		}
	}

	stored, err := s.storedUnits()
	if err != nil {
		return needs, err
	}

	_, libraries := packagesOf(needs.Lock)

	var usable []string

	for name := range stored {
		if needs.Lock == "" || libraries[packageOf(name)] {
			usable = append(usable, name)
		}
	}

	for area := range needs.Units {
		needs.Units[area] = usable
	}

	return needs, nil
}

func (s *store) storedUnits() (map[string]bool, error) {
	entries, err := os.ReadDir(filepath.Join(s.directory, "units"))
	stored := map[string]bool{}

	for _, entry := range entries {
		stored[entry.Name()] = true
	}

	return stored, err
}

func (s *store) lend(place string, needs crateNeeds) error {
	return s.locked(syscall.LOCK_SH, func() error {
		for area, units := range needs.Units {
			present, err := placesOfUnits(filepath.Join(place, area))
			if err != nil {
				return err
			}

			for _, unit := range units {
				if present[unit] != "" {
					continue
				}

				if err := s.copyUnit(filepath.Join(s.directory, "units", unit), filepath.Join(place, area)); err != nil {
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

func (s *store) take(root, place, name string) error {
	versions, err := os.ReadFile(filepath.Join(root, "Cargo.lock"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return err
	}

	compiled, err := s.buildBelow(place, string(versions))
	if err != nil {
		return err
	}

	used := compiled.used()

	needs, _, err := s.needsOf(name)
	if err != nil {
		return err
	}

	stored, err := s.storedUnits()
	if err != nil {
		return err
	}

	hasNothingNew := maps.EqualFunc(needs.Units, needs.with(used), slices.Equal)
	if needs.Lock != "" && hasNothingNew && holdEach(stored, compiled.libraries()) {
		return nil
	}

	return s.locked(syscall.LOCK_EX, func() error {
		foreign := map[string]map[uint64]bool{}

		for _, area := range compiled.hostsFirst() {
			foreign[area] = map[uint64]bool{}
			maps.Copy(foreign[area], foreign[hostOf(area)])

			if err := s.takeArea(filepath.Join(place, area), compiled.areas[area], compiled.isLibrary, foreign[area]); err != nil {
				return err
			}
		}

		needs, isKnown, err := s.needsOf(name)
		if err != nil {
			return err
		}

		stored, err := s.storedUnits()
		if err != nil {
			return err
		}

		if isKnown || holdEach(stored, used) {
			needs.Units = needs.with(onlyHeld(stored, used))
		}

		needs.Lock = string(versions)

		content, err := json.Marshal(needs)
		if err != nil {
			return err
		}

		unfinished := filepath.Join(s.directory, "unfinished-needs")

		return errors.Join(
			os.WriteFile(unfinished, content, 0o644),
			os.Rename(unfinished, filepath.Join(s.directory, "needs", name)),
		)
	})
}

func onlyHeld(stored map[string]bool, units map[string][]string) map[string][]string {
	held := map[string][]string{}

	for area, names := range units {
		held[area] = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !stored[name] })
	}

	return held
}

func holdEach(stored map[string]bool, units map[string][]string) bool {
	for _, names := range units {
		if slices.ContainsFunc(names, func(name string) bool { return !stored[name] }) {
			return false
		}
	}

	return true
}

type build struct {
	areas     map[string][]unit
	noted     map[string]string
	own       map[string]bool
	hasSource map[string]bool
}

func (s *store) buildBelow(place, versions string) (build, error) {
	own, libraries := packagesOf(versions)
	compiled := build{areas: map[string][]unit{}, noted: map[string]string{}, own: own, hasSource: libraries}

	areas, err := areasBelow(place)
	if err != nil {
		return compiled, err
	}

	for _, directory := range areas {
		area, err := filepath.Rel(place, directory)
		if err != nil {
			return compiled, err
		}

		if compiled.areas[area], err = s.unitsOf(directory); err != nil {
			return compiled, err
		}

		noted, err := os.ReadFile(filepath.Join(directory, librariesOfTheCrate))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return compiled, err
		}

		compiled.noted[area] = string(noted)
	}

	return compiled, compiled.refuseUnknownPlaces(place)
}

func (b build) refuseUnknownPlaces(place string) error {
	known := map[string]bool{}

	for _, units := range b.areas {
		for _, unit := range units {
			if !unit.isLent {
				return nil
			}

			known[hashOf(unit.name)] = true
		}
	}

	return filepath.WalkDir(place, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		if err != nil || entry.IsDir() || !slices.Contains([]string{".rlib", ".rmeta"}, filepath.Ext(path)) {
			return err
		}

		if hash := hashOfAUnit.FindStringSubmatch(entry.Name()); hash == nil || known[hash[1]] {
			return nil
		}

		return fmt.Errorf("cargo compiled %s, and its fingerprint stands neither in .fingerprint nor in build/NAME/HASH/fingerprint. This version of cargo uses another place, so add the place to placesOfUnits in internal/cargotest/store.go", path)
	})
}

func (b build) isOwn(u unit) bool { return b.own[packageOf(u.name)] }

func (b build) isLibrary(u unit) bool { return b.hasSource[packageOf(u.name)] && !b.isOwn(u) }

func (b build) hostsFirst() []string {
	return slices.SortedFunc(maps.Keys(b.areas), func(one, other string) int { return len(one) - len(other) })
}

func (b build) libraries() map[string][]string {
	names := map[string][]string{}

	for area, units := range b.areas {
		names[area] = []string{}

		for _, unit := range units {
			if b.isLibrary(unit) {
				names[area] = append(names[area], unit.name)
			}
		}
	}

	return names
}

func (b build) used() map[string][]string {
	type key struct{ area, id string }

	type placed struct {
		unit

		area string
	}

	var open []placed

	names, byID := map[string][]string{}, map[key]placed{}

	keep := func(needed placed) {
		if b.isLibrary(needed.unit) && !slices.Contains(names[needed.area], needed.name) {
			names[needed.area] = append(names[needed.area], needed.name)
			open = append(open, needed)
		}
	}

	keepFor := func(area, id string) {
		if needed, isThere := byID[key{area, id}]; isThere {
			keep(needed)
		} else if needed, isThere := byID[key{hostOf(area), id}]; isThere {
			keep(needed)
		}
	}

	for area, units := range b.areas {
		for _, unit := range units {
			byID[key{area, hashOf(unit.name)}] = placed{unit, area}

			for _, fingerprint := range unit.fingerprints {
				byID[key{area, strconv.FormatUint(fingerprint, 10)}] = placed{unit, area}
			}

			if b.isOwn(unit) {
				names[area] = slices.Concat([]string{}, names[area])
				open = append(open, placed{unit, area})
			} else if !unit.isLent {
				keep(placed{unit, area})
			}
		}
	}

	for area, files := range b.noted {
		for _, found := range hashInANote.FindAllStringSubmatch(files, -1) {
			keepFor(area, found[1])
		}
	}

	for len(open) > 0 {
		user := open[0]
		open = open[1:]

		for _, dependency := range user.dependencies {
			keepFor(user.area, strconv.FormatUint(dependency, 10))
		}
	}

	for area := range names {
		slices.Sort(names[area])
	}

	return names
}

func hashOf(unit string) string { return unit[max(0, len(unit)-16):] }

func hostOf(area string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(area)), filepath.Base(area))
}

func areasBelow(place string) ([]string, error) {
	var found []string

	err := filepath.WalkDir(place, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return err
		case path == place || !entry.IsDir():
			return nil
		case entry.Name() == ".fingerprint" || entry.Name() == "build":
			found = append(found, filepath.Dir(path))

			return fs.SkipDir
		case entry.Name() == "deps" || entry.Name() == "examples":
			return fs.SkipDir
		}

		return nil
	})

	slices.Sort(found)

	return slices.Compact(found), err
}

func placesOfUnits(area string) (map[string]string, error) {
	places := map[string]string{}

	for _, pattern := range []string{".fingerprint/*", "build/*/*/fingerprint"} {
		found, err := filepath.Glob(filepath.Join(area, pattern))
		if err != nil {
			return nil, err
		}

		for _, fingerprints := range found {
			place := strings.TrimSuffix(fingerprints, "/fingerprint")

			name := filepath.Base(place)
			if place != fingerprints {
				name = filepath.Base(filepath.Dir(place)) + "-" + name
			}

			if hashOfAUnit.MatchString(name) {
				places[name] = fingerprints
			}
		}
	}

	return places, nil
}

func NamesOfUnits(area string) ([]string, error) {
	places, err := placesOfUnits(area)

	return slices.Sorted(maps.Keys(places)), err
}

type unit struct {
	name         string
	parts        []string
	artifacts    []string
	finished     bool
	isLent       bool
	fingerprints []uint64
	dependencies []uint64
}

func (u unit) isOrNeedsOneOf(foreign map[uint64]bool) bool {
	isForeign := func(fingerprint uint64) bool { return foreign[fingerprint] }

	return slices.ContainsFunc(u.fingerprints, isForeign) || slices.ContainsFunc(u.dependencies, isForeign)
}

func (s *store) unitsOf(area string) ([]unit, error) {
	places, err := placesOfUnits(area)
	if err != nil {
		return nil, err
	}

	shared, err := artifactsIn(area, "deps")
	if err != nil {
		return nil, err
	}

	var units []unit

	for _, name := range slices.Sorted(maps.Keys(places)) {
		read, err := s.readUnit(places[name])
		if err != nil {
			return nil, fmt.Errorf("reading the unit %s: %w", name, err)
		}

		read.name = name

		if own := filepath.Join("build", packageOf(name), hashOf(name)); places[name] == filepath.Join(area, own, "fingerprint") {
			built, err := artifactsIn(area, filepath.Join(own, "out"))
			if err != nil {
				return nil, err
			}

			read.parts, read.artifacts = []string{own}, built[hashOf(name)]
		} else {
			read.artifacts = shared[hashOf(name)]
			read.parts = append([]string{filepath.Join(".fingerprint", name), filepath.Join("build", name)}, read.artifacts...)
		}

		units = append(units, read)
	}

	return units, nil
}

func artifactsIn(area, directory string) (map[string][]string, error) {
	entries, err := os.ReadDir(filepath.Join(area, directory))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	artifacts := map[string][]string{}

	for _, entry := range entries {
		if found := hashOfAUnit.FindStringSubmatch(entry.Name()); found != nil {
			artifacts[found[1]] = append(artifacts[found[1]], filepath.Join(directory, entry.Name()))
		}
	}

	return artifacts, nil
}

func (s *store) readUnit(directory string) (unit, error) {
	var read unit

	descriptions, err := filepath.Glob(filepath.Join(directory, "*.json"))
	if err != nil {
		return read, err
	}

	read.finished = len(descriptions) > 0

	for _, description := range descriptions {
		info, err := os.Stat(description)
		if err != nil {
			return read, err
		}

		read.isLent = info.ModTime().Equal(s.compiled)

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

func (s *store) takeArea(area string, units []unit, isLibrary func(unit) bool, foreign map[uint64]bool) error {
	kept := map[string]bool{}

	for _, unit := range units {
		held, same, err := s.holds(area, unit)
		if err != nil {
			return err
		}

		kept[unit.name] = held

		if held && !same || !unit.finished || !isLibrary(unit) {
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

		if err := s.takeUnit(area, unit); err != nil {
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

		same, err := sameContent(filepath.Join(area, artifact), filepath.Join(directory, artifact))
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

func (s *store) takeUnit(area string, unit unit) error {
	unfinished := filepath.Join(s.directory, "unfinished")
	if err := os.RemoveAll(unfinished); err != nil {
		return err
	}

	for _, part := range unit.parts {
		from, to := filepath.Join(area, part), filepath.Join(unfinished, part)
		if _, err := os.Stat(from); errors.Is(err, fs.ErrNotExist) {
			continue
		}

		if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o755), s.copyUnit(from, to)); err != nil {
			return err
		}
	}

	return os.Rename(unfinished, filepath.Join(s.directory, "units", unit.name))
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
