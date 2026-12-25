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
	"path"
	"slices"
	"strings"
)

const charactersOfOtherPatterns = `?[]{}\`

func checkPattern(pattern string) error {
	if at := strings.IndexAny(pattern, charactersOfOtherPatterns); at != -1 {
		return fmt.Errorf("and %s has no meaning in a pattern, only * stands for other text, so name each file or directory", pattern[at:at+1])
	}

	if strings.Contains(pattern, "**") {
		return errors.New("* stands for text inside one name, so name each directory and write one *")
	}

	for _, part := range strings.Split(pattern, "/") {
		if part == "" || part == "." || part == ".." {
			return errors.New("a pattern is a path below the root of the project, such as weeks/*.yaml")
		}
	}

	return nil
}

func (k FileKind) Fits(file string) bool {
	return slices.ContainsFunc(k.Files, func(pattern string) bool {
		names := strings.Split(file, "/")
		from := len(names) - strings.Count(pattern, "/") - 1
		matched, err := path.Match(pattern, strings.Join(names[max(from, 0):], "/"))

		return err == nil && matched
	})
}

func oneFileFitsBoth(a, b string) bool {
	switch {
	case a == "" && b == "":
		return true
	case strings.HasPrefix(a, "*"):
		return oneFileFitsBoth(a[1:], b) || b != "" && b[0] != '/' && oneFileFitsBoth(a, b[1:])
	case strings.HasPrefix(b, "*"):
		return oneFileFitsBoth(b, a)
	default:
		return a != "" && b != "" && a[0] == b[0] && oneFileFitsBoth(a[1:], b[1:])
	}
}
