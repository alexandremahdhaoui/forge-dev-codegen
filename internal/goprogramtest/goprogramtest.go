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

package goprogramtest

import (
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cligo"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexgo"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restgo"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

const configOfACell = "forge-dev.yaml"

var lineOfTheModule = regexp.MustCompile(`(?m)^module .*$`)

type cell struct {
	Name            string `json:"name"`
	Description     string `json:"description"`
	Version         string `json:"version"`
	ConfigGenerator struct {
		OutputDir string `json:"outputDir"`
	} `json:"configGenerator"`
	Wiring struct {
		SpecPath string `json:"specPath"`
	} `json:"wiring"`
	OpenAPI struct {
		SpecPath string `json:"specPath"`
	} `json:"openapi"`
	Layout map[string]any `json:"layout"`
}

func Copy(t *testing.T, fixture string) string {
	t.Helper()

	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}

	if err := filepath.WalkDir(root, removeWhatBuildWrites); err != nil {
		t.Fatal(err)
	}

	return root
}

func removeWhatBuildWrites(file string, _ fs.DirEntry, err error) error {
	isAMock := strings.HasSuffix(filepath.Base(filepath.Dir(file)), "mock")
	if err != nil || isAMock || !strings.HasPrefix(filepath.Base(file), "zz_generated") {
		return err
	}

	return os.Remove(file)
}

func Write(t *testing.T, root, file, content string) {
	t.Helper()

	target := filepath.Join(root, file)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func Read(t *testing.T, root, file string) string {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}

func Change(t *testing.T, root, file, old, replacement string) {
	t.Helper()

	content := Read(t, root, file)
	if !strings.Contains(content, old) {
		t.Fatalf("%s does not hold %q", file, old)
	}

	Write(t, root, file, strings.Replace(content, old, replacement, 1))
}

func readCell(t *testing.T, root, directory string) cell {
	t.Helper()

	var c cell
	if err := yaml12.Decode([]byte(Read(t, root, path.Join(directory, configOfACell))), &c); err != nil {
		t.Fatalf("reading the cell %q: %v", directory, err)
	}

	return c
}

func GenerateCommands(t *testing.T, root string) (map[string]string, error) {
	t.Helper()

	c := readCell(t, root, cligo.Place)
	directory := filepath.Join(root, cligo.Place)
	emitted, err := cligo.Generate([]byte(Read(t, directory, c.Wiring.SpecPath)), cligo.Options{
		Tool: c.Name, Description: c.Description, SrcDir: directory, Layout: c.Layout,
	})
	files := map[string]string{}

	for _, file := range emitted {
		files[path.Join(cligo.Place, file.Path)] = file.Content
	}

	return files, err
}

func GenerateServer(t *testing.T, root, directory string) (map[string]string, error) {
	t.Helper()

	c := readCell(t, root, directory)
	cellDir := filepath.Join(root, directory)
	emitted, err := restgo.Generate([]byte(Read(t, cellDir, c.OpenAPI.SpecPath)), restgo.Options{Program: c.Name, SrcDir: cellDir, Layout: c.Layout})
	files := map[string]string{}

	for _, file := range emitted {
		files[path.Join(directory, file.Path)] = file.Content
	}

	return files, err
}

func GenerateRoot(t *testing.T, root string) (map[string]string, error) {
	t.Helper()

	c := readCell(t, root, "")

	cells, err := hexgo.CellsFromLayout(c.Layout)
	if err != nil {
		return nil, err
	}

	document := ""
	if c.OpenAPI.SpecPath != "" {
		document = Read(t, root, c.OpenAPI.SpecPath)
	}

	emitted, err := hexgo.Generate(hexgo.Options{
		Service: c.Name, SrcDir: root, Cells: cells, Wiring: []byte(Read(t, root, c.Wiring.SpecPath)), OpenAPI: []byte(document),
		Version: c.Version, Description: c.Description,
	})
	files := map[string]string{}

	for _, file := range emitted {
		files[file.Path] = file.Content
	}

	return files, err
}

func Build(t *testing.T, root string) map[string]string {
	t.Helper()

	built := map[string]string{}
	keep := func(files map[string]string, err error) {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}

		for file, content := range files {
			built[file] = content
			Write(t, root, file, content)
		}
	}

	c := readCell(t, root, "")

	cells, err := hexgo.CellsFromLayout(c.Layout)
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range cells {
		if directory := path.Join("internal", name); directory == cligo.Place {
			keep(GenerateCommands(t, root))
		} else {
			keep(GenerateServer(t, root, directory))
		}
	}

	keep(GenerateRoot(t, root))

	keys, err := configgen.FromOpenAPI([]byte(built[configgen.SpecFile]), c.Name)
	if err != nil {
		t.Fatalf("reading the config document: %v", err)
	}

	loader, err := configgen.Emit(configgen.LangGo, "main", keys)

	keep(map[string]string{path.Join(c.ConfigGenerator.OutputDir, loader.Path): loader.Content}, err)

	return built
}

func WriteModule(t *testing.T, root, program, name string) {
	t.Helper()

	Write(t, root, "go.sum", Read(t, program, "go.sum"))
	Write(t, root, "go.mod", lineOfTheModule.ReplaceAllString(Read(t, program, "go.mod"), "module "+name))
}

func RunTests(t *testing.T, root string, arguments ...string) string {
	t.Helper()

	return Go(t, root, append([]string{"test", "-timeout", limitBelowTheOwn(t).String()}, arguments...)...)
}

func limitBelowTheOwn(t *testing.T) time.Duration {
	t.Helper()

	const timeForTheReport = time.Minute

	end, hasALimit := t.Deadline()
	if !hasALimit {
		return 0
	}

	left := time.Until(end) - timeForTheReport
	if left <= 0 {
		t.Fatalf("starting the tests of the program: the own limit ends in less than %s", timeForTheReport)
	}

	return left
}

func Go(t *testing.T, root string, arguments ...string) string {
	t.Helper()

	command := exec.Command("go", arguments...)
	command.Dir = root
	command.Env = append(os.Environ(), "GOWORK=off")

	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(arguments, " "), err, out)
	}

	return string(out)
}
