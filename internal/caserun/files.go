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
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const permissionBits = 0o7777

type kind string

const (
	aDirectory  kind = "directory"
	aFile       kind = "file"
	aRepository kind = "git repository"
	another     kind = "another kind"
)

type entry struct {
	kind    kind
	mode    uint32
	content string
}

type snapshot map[string]entry

func snapshotOf(root string) (snapshot, error) {
	found := snapshot{}

	return found, filepath.WalkDir(root, func(path string, held fs.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}

		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}

		if held.IsDir() && held.Name() == vectorcase.DirectoryOfGit {
			found[name] = entry{kind: aRepository}

			return fs.SkipDir
		}

		found[name], err = entryAt(path, held)

		return err
	})
}

func (s snapshot) holdsARepositoryBelow(directory string) bool {
	for path, held := range s {
		if held.kind == aRepository && strings.HasPrefix(path, directory+"/") {
			return true
		}
	}

	return false
}

func entryAt(path string, held fs.DirEntry) (entry, error) {
	info, err := held.Info()
	if err != nil {
		return entry{}, err
	}

	switch {
	case held.IsDir():
		return entry{kind: aDirectory, mode: modeIn(info)}, nil
	case held.Type().IsRegular():
		content, err := os.ReadFile(path)

		return entry{kind: aFile, mode: modeIn(info), content: string(content)}, err
	default:
		target, _ := os.Readlink(path)

		return entry{kind: another, content: held.Type().String() + " " + target}, nil
	}
}

func modeIn(info fs.FileInfo) uint32 {
	held, _ := info.Sys().(*syscall.Stat_t)

	return held.Mode & permissionBits
}

func (s snapshot) at(path string) *entry {
	held, isThere := s[path]
	if !isThere {
		return nil
	}

	return &held
}

func (p player) belongsToTheGeneratedCode(path string) bool {
	return p.StateDir != "" && isBelow(path, p.StateDir)
}

func (p player) compareFiles(r run, before, after snapshot) []string {
	paths := slices.Collect(maps.Keys(r.Modes))
	for _, expected := range r.Changed {
		paths = append(paths, expected.Path)
	}

	if !r.isOfAnotherProgram() {
		paths = slices.Concat(paths, slices.Collect(maps.Keys(before)), slices.Collect(maps.Keys(after)))
	}

	slices.Sort(paths)

	differences := []string{}

	for _, path := range slices.Compact(paths) {
		if !p.belongsToTheGeneratedCode(path) {
			differences = append(differences, p.compareFile(r, path, before, after)...)
		}
	}

	return differences
}

func (p player) compareFile(r run, path string, before, after snapshot) []string {
	was, is := before.at(path), after.at(path)
	mode, hasMode := r.Modes[path]
	at := slices.IndexFunc(r.Changed, func(c change) bool { return c.Path == path })

	switch {
	case at != -1 && r.Changed[at].Gone:
		return compareRemoval(path, was, is)
	case at != -1 && hasMode:
		return p.compareContent(r, r.Changed[at], mode, was, is)
	case at != -1:
		return p.compareContent(r, r.Changed[at], p.ModeOfANewFile, was, is)
	case hasMode:
		return compareMode(path, mode, was, is)
	case is == nil && was.kind == aRepository, is != nil && is.kind == aRepository:
		return nil
	default:
		return compareUnlisted(r, path, was, is, before.holdsARepositoryBelow(path) || after.holdsARepositoryBelow(path))
	}
}

func (p player) compareContent(r run, expected change, mode uint32, was, is *entry) []string {
	path := expected.Path

	switch {
	case is == nil:
		return []string{fmt.Sprintf("  %s is missing, the case expects the file", path)}
	case was != nil && *was == *is:
		return []string{fmt.Sprintf("  %s did not change, leave it out of expect.files", path)}
	case is.kind != aFile:
		return []string{fmt.Sprintf("  %s is no file, the case expects a file", path)}
	case was != nil && was.kind == aFile && was.content == is.content:
		return []string{fmt.Sprintf("  only the mode of %s changed, name it in expect.modes and not in expect.files", path)}
	}

	differences := r.compare(path, expected.Text, p.named([]byte(is.content)))

	if is.mode != mode {
		differences = append(differences, wrongMode(path, is.mode, mode))
	}

	return differences
}

func compareRemoval(path string, was, is *entry) []string {
	switch {
	case is != nil:
		return []string{fmt.Sprintf("  %s is still there, the case expects that it is gone", path)}
	case was == nil:
		return []string{fmt.Sprintf("  %s never existed, leave it out of expect.files", path)}
	default:
		return nil
	}
}

func compareMode(path string, mode uint32, was, is *entry) []string {
	if was == nil || is == nil || was.kind != aFile || is.kind != aFile {
		return []string{fmt.Sprintf("  %s is no file before and after the run, name it in expect.files too", path)}
	}

	differences := []string{}

	if was.content != is.content {
		differences = append(differences, fmt.Sprintf("  the content of %s changed, and expect.files does not list it", path))
	}

	switch {
	case is.mode != mode:
		differences = append(differences, wrongMode(path, is.mode, mode))
	case was.mode == is.mode:
		differences = append(differences, fmt.Sprintf("  the mode of %s did not change, leave it out of expect.modes", path))
	}

	return differences
}

func compareUnlisted(r run, path string, was, is *entry, holdsARepository bool) []string {
	holdsAListedFile := holdsARepository || slices.ContainsFunc(r.Changed, func(c change) bool { return strings.HasPrefix(c.Path, path+"/") })

	switch {
	case was != nil && is != nil && *was == *is:
		return nil
	case was == nil && is.kind == aDirectory && holdsAListedFile && is.mode == modeOfADirectory:
		return nil
	case was == nil && is.kind == aDirectory && holdsAListedFile:
		return []string{wrongMode(path, is.mode, modeOfADirectory)}
	case is == nil && was.kind == aDirectory && holdsAListedFile:
		return nil
	case was == nil:
		return []string{fmt.Sprintf("  %s appeared, and expect.files does not list it", path)}
	case is == nil:
		return []string{fmt.Sprintf("  %s is gone, and expect.files does not list it", path)}
	case was.kind == aDirectory && is.kind == aDirectory:
		return []string{fmt.Sprintf("  the mode of %s changed from %o to %o", path, was.mode, is.mode)}
	default:
		return []string{fmt.Sprintf("  the content or the mode of %s changed, and the case does not list it", path)}
	}
}

func (p player) compareState(after snapshot) []string {
	differences := []string{}

	for _, path := range slices.Sorted(maps.Keys(after)) {
		if !p.belongsToTheGeneratedCode(path) {
			continue
		}

		held, expected := after[path], uint32(privateFile)

		switch {
		case path == p.StateDir && held.kind == aDirectory:
			expected = privateDirectory
		case path == filepath.Join(p.StateDir, "lock") && held.kind == aFile && held.content == "":
		case p.KeepsRecord && path == filepath.Join(p.StateDir, recordOfTheWrittenFiles) && held.kind == aFile:
		default:
			differences = append(differences, fmt.Sprintf("  %s appeared, and the generated code never writes this file", path))
			continue
		}

		if held.mode != expected {
			differences = append(differences, wrongMode(path, held.mode, expected))
		}
	}

	return differences
}

func wrongMode(path string, mode, expected uint32) string {
	return fmt.Sprintf("  the mode of %s is %o, the case expects %o", path, mode, expected)
}
