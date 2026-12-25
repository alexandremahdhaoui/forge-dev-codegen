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

package portkinds

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func CheckCrates(cellDir string, ports []Port) error {
	for _, port := range ports {
		for _, adapter := range port.adapters {
			user := fmt.Sprintf("%s port %q lists the %s adapter, which", port.Kind, port.Name, adapter.kind)
			if err := CheckCratesOf(cellDir, user, port.body.Crates[adapter.kind]); err != nil {
				return err
			}
		}
	}

	return nil
}

func CheckCratesOf(cellDir, user string, needed []string) error {
	if len(needed) == 0 {
		return nil
	}

	manifest, declared, err := cratesAbove(cellDir)
	if err != nil {
		return fmt.Errorf("%s needs the crates %s: %w", user, list(needed), err)
	}

	for _, name := range needed {
		if _, found := declared[name]; !found {
			return fmt.Errorf("%s needs the crates %s, and %s names no %s under [dependencies]", user, list(needed), manifest, name)
		}

		if err := checkExactNumbers(user, manifest, name, declared[name]); err != nil {
			return err
		}
	}

	return nil
}

func checkExactNumbers(user, manifest, crate, declaration string) error {
	if crate != "serde_json" || strings.Contains(declaration, `"float_roundtrip"`) {
		return nil
	}

	return fmt.Errorf(`%s needs the feature "float_roundtrip" of the crate serde_json, because serde_json changes the last digit of some numbers without this feature. Change the line in %s under [dependencies], for example to serde_json = { version = "1", features = ["float_roundtrip"] } or serde_json = { workspace = true, features = ["float_roundtrip"] }`, user, manifest)
}

func cratesAbove(dir string) (string, map[string]string, error) {
	if dir == "" {
		return "", nil, fmt.Errorf("the cell names no directory to find Cargo.toml from")
	}

	absolute, err := filepath.Abs(dir)
	if err != nil {
		return "", nil, fmt.Errorf("resolving %q: %w", dir, err)
	}

	for directory := absolute; ; directory = filepath.Dir(directory) {
		manifest := filepath.Join(directory, "Cargo.toml")

		source, err := os.ReadFile(manifest)
		if err == nil {
			return manifest, dependenciesOf(string(source)), nil
		}

		if !errors.Is(err, fs.ErrNotExist) {
			return "", nil, fmt.Errorf("reading %s: %w", manifest, err)
		}

		if directory == filepath.Dir(directory) {
			return "", nil, fmt.Errorf("no Cargo.toml lies in %s or above it", absolute)
		}
	}
}

func dependenciesOf(manifest string) map[string]string {
	declarations := map[string]string{}
	section, name := "", ""

	for _, line := range strings.Split(manifest, "\n") {
		line = strings.TrimSpace(line)

		if strings.HasPrefix(line, "#") {
			continue
		}

		if strings.HasPrefix(line, "[") {
			section, name = strings.Trim(line, "[] "), ""

			if crate, isTable := strings.CutPrefix(section, "dependencies."); isTable {
				name = strings.Trim(crate, `"`)
				declarations[name] = ""
			}

			continue
		}

		if key, _, assigned := strings.Cut(line, "="); section == "dependencies" && assigned {
			name, _, _ = strings.Cut(strings.TrimSpace(key), ".")
			name = strings.Trim(name, `" `)
		}

		if name != "" {
			declarations[name] += line
		}
	}

	return declarations
}
