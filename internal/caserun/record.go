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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

const (
	recordOfTheWrittenFiles = "written.json"
	versionOfTheRecord      = 1
)

type writtenFiles struct {
	Version int           `json:"version"`
	Files   []writtenFile `json:"files"`
}

type writtenFile struct {
	Place    writtenPlace `json:"place"`
	Checksum string       `json:"checksum"`
	Owner    string       `json:"owner"`
}

type writtenPlace struct {
	Root string `json:"root"`
	Name string `json:"name"`
}

func (p writtenPlace) path() (string, error) {
	parts := strings.Split(p.Name, "/")

	if !filepath.IsAbs(p.Root) || parts[0] == "" || parts[0] == "." || slices.Contains(parts, "..") {
		return "", fmt.Errorf("the record is damaged: %q names no file below the root %q", p.Name, p.Root)
	}

	return filepath.Join(p.Root, p.Name), nil
}

func (p player) filesThatDiffer() ([]string, error) {
	if !p.KeepsRecord {
		return nil, nil
	}

	differing, err := filesThatDifferFromTheRecord(filepath.Join(p.root, p.StateDir, recordOfTheWrittenFiles))
	if err != nil {
		return nil, fmt.Errorf("  reading %s/%s: %s", p.StateDir, recordOfTheWrittenFiles, p.named([]byte(err.Error())))
	}

	return differing, nil
}

func filesThatDifferFromTheRecord(record string) ([]string, error) {
	text, err := os.ReadFile(record)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var written writtenFiles
	if err := decodeExactly(text, &written); err != nil {
		return nil, fmt.Errorf("the record is damaged: %w", err)
	}

	if written.Files == nil {
		return nil, errors.New("the record is damaged: files is null")
	}

	if written.Version != versionOfTheRecord {
		return nil, fmt.Errorf("the record has the version %d, and the runner reads the version %d", written.Version, versionOfTheRecord)
	}

	differing := []string{}

	for _, recorded := range written.Files {
		path, err := recorded.Place.path()
		if err != nil {
			return nil, err
		}

		found, isThere, err := fingerprintOf(path)
		if err != nil {
			return nil, err
		}

		if !isThere || found != recorded.Checksum {
			differing = append(differing, path)
		}
	}

	slices.Sort(differing)

	return differing, nil
}

func fingerprintOf(path string) (fingerprint string, isThere bool, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}

	if err != nil {
		return "", false, err
	}

	if !info.Mode().IsRegular() {
		held, _ := info.Sys().(*syscall.Stat_t)

		return fmt.Sprintf("inode %d", held.Ino), true, nil
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}

	return fmt.Sprintf("%04o %x", modeIn(info), sha256.Sum256(content)), true, nil
}
