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

package lsprust

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	charactersOfOtherPatterns = `?[]{}\`
	anyDirectories            = "**"
)

func checkPattern(pattern string) error {
	if at := strings.IndexAny(pattern, charactersOfOtherPatterns); at != -1 {
		return fmt.Errorf("and %s has no meaning in a pattern, only * stands for other text, so name each file or directory", pattern[at:at+1])
	}

	parts := strings.Split(pattern, "/")

	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return errors.New("a pattern is a path below the root of the project, such as weeks/*.yaml")
		}

		if part != anyDirectories && strings.Contains(part, anyDirectories) {
			return errors.New("** stands for directories, so write ** between two /, such as **/menu.yaml, or write one * for a part of a name")
		}
	}

	if parts[len(parts)-1] == anyDirectories {
		return errors.New("a pattern ends with the name of a file, such as **/menu.yaml")
	}

	return nil
}

func (k FileKind) Fits(file string) bool {
	return slices.ContainsFunc(k.Files, func(pattern string) bool {
		return partsMeet(strings.Split(anyDirectories+"/"+pattern, "/"), strings.Split(file, "/"))
	})
}

func oneFileFitsBoth(a, b string) bool {
	if anywhere := anyDirectories + "/"; strings.HasPrefix(a, anywhere) || strings.HasPrefix(b, anywhere) {
		a, b = anywhere+a, anywhere+b
	}

	return partsMeet(strings.Split(a, "/"), strings.Split(b, "/"))
}

func partsMeet(a, b []string) bool {
	switch {
	case len(a) == 0 && len(b) == 0:
		return true
	case len(a) > 0 && a[0] == anyDirectories:
		return partsMeet(a[1:], b) || len(b) > 0 && partsMeet(a, b[1:])
	case len(b) > 0 && b[0] == anyDirectories:
		return partsMeet(b, a)
	default:
		return len(a) > 0 && len(b) > 0 && namesMeet(a[0], b[0]) && partsMeet(a[1:], b[1:])
	}
}

func namesMeet(a, b string) bool {
	switch {
	case a == "" && b == "":
		return true
	case strings.HasPrefix(a, "*"):
		return namesMeet(a[1:], b) || b != "" && namesMeet(a, b[1:])
	case strings.HasPrefix(b, "*"):
		return namesMeet(b, a)
	default:
		return a != "" && b != "" && a[0] == b[0] && namesMeet(a[1:], b[1:])
	}
}
