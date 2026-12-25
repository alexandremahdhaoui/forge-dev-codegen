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

package layercheck

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargocrate"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
)

func (m message) isLibraryOf(crate cargocrate.Crate) bool {
	return m.Reason == "compiler-artifact" && m.ManifestPath == crate.ManifestPath && m.Target.Source == crate.Library().Source
}

func (a answer) hiddenInLoadedFiles(crate cargocrate.Crate) (string, error) {
	output := ""
	seen := map[string]bool{}

	for _, artifact := range a.artifacts {
		if !artifact.isLibraryOf(crate) {
			continue
		}

		for _, compiled := range artifact.Files {
			files, err := filesLoadedFor(compiled)
			if err != nil {
				return "", err
			}

			for _, file := range files {
				if !filepath.IsAbs(file) {
					file = filepath.Join(crate.WorkspaceRoot, file)
				}

				if seen[file] || isReadByTheLint(crate, file) {
					continue
				}

				seen[file] = true

				hidden, err := hiddenIn(crate, file)
				if err != nil {
					return "", err
				}

				output += hidden
			}
		}
	}

	return output, nil
}

func filesLoadedFor(compiled string) ([]string, error) {
	directory, name := filepath.Split(compiled)
	list := filepath.Join(directory, strings.TrimSuffix(strings.TrimPrefix(name, "lib"), filepath.Ext(name))+".d")

	content, err := os.ReadFile(list)
	if err != nil {
		return nil, fmt.Errorf("reading the list of the files that the compiler loaded: %w", err)
	}

	var files []string

	for line := range strings.Lines(string(content)) {
		if file, isFile := strings.CutSuffix(strings.TrimSpace(line), ":"); isFile {
			files = append(files, strings.ReplaceAll(file, `\ `, " "))
		}
	}

	return files, nil
}

func isReadByTheLint(crate cargocrate.Crate, file string) bool {
	isBelow := func(directory string) bool { return strings.HasPrefix(file, directory+string(filepath.Separator)) }

	return isBelow(crate.BuildDirectory) || filepath.Ext(file) == ".rs" && isBelow(filepath.Join(crate.Directory(), "src"))
}

func hiddenIn(crate cargocrate.Crate, file string) (string, error) {
	content, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("reading a file that the compiler loaded: %w", err)
	}

	hidden, line := goldenpath.CodeOfALayer(string(content))
	if hidden == "" || !utf8.Valid(content) {
		return "", nil
	}

	if relative, err := filepath.Rel(crate.Directory(), file); err == nil {
		file = filepath.ToSlash(relative)
	}

	isRust, err := parsesAsRust(crate, string(content))
	if err != nil {
		return "", fmt.Errorf("checking %s, which the compiler loads: %w", file, err)
	}

	if !isRust {
		return "", nil
	}

	return fmt.Sprintf("%s:%d: the compiler loads this file and it holds %q, no check reads its code, write the code into a .rs file of the layer\n", file, line, hidden), nil
}

func parsesAsRust(crate cargocrate.Crate, text string) (bool, error) {
	output, err := os.MkdirTemp("", "layer-check-")
	if err != nil {
		return false, fmt.Errorf("creating the output directory of the parser: %w", err)
	}

	defer func() { _ = os.RemoveAll(output) }()

	const (
		items      = "mod items {\n%s\n}\n"
		statements = "fn statements() {\n%s\n}\n"
		value      = "fn value() {\nlet _ =\n%s\n;\n}\n"
	)

	parse := func(place, text string) error { return parse(crate, output, fmt.Sprintf(place, text)) }

	text = strings.TrimPrefix(text, "\uFEFF")
	readings := []string{text}

	if _, belowTheShebang, _ := strings.Cut(text, "\n"); strings.HasPrefix(text, "#!") {
		readings = append(readings, belowTheShebang)
	}

	for _, reading := range readings {
		if parse(items, reading) == nil || parse(statements, reading) == nil || parse(value, reading) == nil {
			return true, nil
		}
	}

	if err := parse(items, ""); err != nil {
		return false, fmt.Errorf("asking rustc whether the file is Rust code: %w", err)
	}

	return false, nil
}

func parse(crate cargocrate.Crate, output, code string) error {
	command := exec.Command("rustc", "--edition", crate.Library().Edition, "--crate-type", "lib", "--crate-name", "loaded", "--emit", "metadata", "--out-dir", output, "-")
	command.Dir = crate.Directory()
	command.Stdin = strings.NewReader("#[cfg(any())]\n" + code)

	if answer, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("running rustc: %w: %s", err, strings.TrimSpace(string(answer)))
	}

	return nil
}
