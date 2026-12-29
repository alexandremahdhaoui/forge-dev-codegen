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

package gomodule

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const File = "go.mod"

func Name(root string) (string, error) {
	lines, err := linesOf(root)
	if err != nil {
		return "", err
	}

	for _, words := range lines {
		if len(words) > 1 && words[0] == "module" {
			return strings.Trim(words[1], `"`), nil
		}
	}

	return "", fmt.Errorf("%s names no module", File)
}

func RootAbove(directory string) (string, error) {
	start, err := filepath.Abs(directory)
	if err != nil {
		return "", fmt.Errorf("finding the module of %q: %w", directory, err)
	}

	for root := start; ; root = filepath.Dir(root) {
		if _, err := os.Stat(filepath.Join(root, File)); err == nil {
			return root, nil
		}

		if root == filepath.Dir(root) {
			return "", fmt.Errorf("no %s lies in %s or above it", File, start)
		}
	}
}

func GoVersion(root string) (string, error) {
	lines, err := linesOf(root)
	if err != nil {
		return "", err
	}

	for _, words := range lines {
		if len(words) > 1 && words[0] == "go" {
			return words[1], nil
		}
	}

	return "", fmt.Errorf("%s names no Go version, add a line such as go 1.27.5", filepath.Join(root, File))
}

func CheckLibraries(root, user string, needed ...string) error {
	if len(needed) == 0 {
		return nil
	}

	lines, err := linesOf(root)
	if err != nil {
		return err
	}

	missing := []error{}

	for _, library := range needed {
		isRequired := func(words []string) bool {
			return len(words) > 1 && words[0] == library || len(words) > 2 && words[0] == "require" && words[1] == library
		}

		if !slices.ContainsFunc(lines, isRequired) {
			missing = append(missing, fmt.Errorf("%s needs the library %s, and %s does not require it, run go get %s", user, library, File, library))
		}
	}

	return errors.Join(missing...)
}

func linesOf(root string) ([][]string, error) {
	content, err := os.ReadFile(filepath.Join(root, File))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s has no %s, the file stands beside controllers.yaml", root, File)
	}

	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", File, err)
	}

	lines := [][]string{}
	for line := range strings.Lines(string(content)) {
		lines = append(lines, strings.Fields(line))
	}

	return lines, nil
}
