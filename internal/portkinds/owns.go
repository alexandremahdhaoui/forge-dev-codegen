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

package portkinds

import (
	"fmt"
	"regexp"
	"slices"
)

type fullPath struct {
	pattern *regexp.Regexp
	example string
}

var fullPaths = map[string]fullPath{
	Go:   {regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*\.[A-Z][A-Za-z0-9]*$`), "os.WriteFile"},
	Rust: {regexp.MustCompile(`^[a-z_][a-z0-9_]*(::[A-Za-z_][A-Za-z0-9_]*)+!?$`), "std::fs::write"},
}

func CheckOwns(language string, names []string) error {
	for i, name := range names {
		if path := fullPaths[language]; !path.pattern.MatchString(name) {
			return fmt.Errorf("owns names %q, a name is a full path such as %s", name, path.example)
		}

		if slices.Contains(names[:i], name) {
			return fmt.Errorf("owns names %q twice", name)
		}
	}

	return nil
}

func (t Table) SystemLibraries(language string) []string {
	libraries := map[string]bool{}

	for _, kind := range t.kinds {
		for _, library := range kind.languages[language].Crates["system"] {
			libraries[library] = true
		}
	}

	return sortedKeys(libraries)
}

func (t Table) Owners(language string) map[string][]string {
	owners := map[string][]string{}

	for _, kind := range t.Names() {
		for _, name := range t.kinds[kind].languages[language].Owns {
			owners[name] = append(owners[name], kind)
		}
	}

	return owners
}
