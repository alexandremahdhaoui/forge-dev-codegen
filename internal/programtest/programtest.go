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

package programtest

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargotest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clippylist"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clirust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/grpcrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layercheck"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/lsprust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/tuirust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/udprust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorsrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yamltest"
)

const (
	testsDirectory = "tests"

	ErrorOfTheStores = "  roomIsTaken:\n"
	StatusOfTheError = "    httpStatus: 409\n"
)

const license = `#
# Copyright YEAR Alexandre Mahdhaoui
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
`

type cell struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Version     string         `json:"version"`
	Kind        string         `json:"kind"`
	OpenAPI     specPath       `json:"openapi"`
	Proto       specPath       `json:"proto"`
	Wiring      specPath       `json:"wiring"`
	Layout      map[string]any `json:"layout"`
}

type specPath struct {
	SpecPath string `json:"specPath"`
}

func Copy(t *testing.T, fixture string) string {
	t.Helper()

	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}

	link(t, root)

	return root
}

func CopyFiles(t *testing.T, program string, files ...string) string {
	t.Helper()

	root := t.TempDir()
	for _, file := range files {
		Write(t, root, file, Read(t, program, file))
	}

	link(t, root)

	return root
}

func CopyOver(t *testing.T, root, fixture string) {
	t.Helper()

	files := os.DirFS(fixture)

	err := fs.WalkDir(files, ".", func(file string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			Write(t, root, file, Read(t, fixture, file))
		}

		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, root string) {
	t.Helper()

	if err := os.Symlink(clippylist.File, filepath.Join(root, clippylist.Link)); err != nil {
		t.Fatal(err)
	}
}

func Write(t *testing.T, root, file, content string) {
	t.Helper()

	path := filepath.Join(root, file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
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

func RemoveTheBookingFromTheServer(t *testing.T, root, cell string) {
	t.Helper()

	const document = "api/stores.v1.yaml"

	Change(t, root, cell, "    bookRoom:\n      method: FrontDesk.book\n", "")

	orders, _, _ := strings.Cut(Read(t, root, document), "  /stays:\n")
	Write(t, root, document, orders)
}

func Set(t *testing.T, root, file, path, value string) {
	t.Helper()

	Write(t, root, file, yamltest.ChangeAt(t, Read(t, root, file), strings.Fields(path), value))
}

func readCell(t *testing.T, root, directory string) cell {
	t.Helper()

	var c cell
	if err := yaml12.Decode([]byte(Read(t, root, filepath.Join(directory, program.CellConfigFile))), &c); err != nil {
		t.Fatalf("reading the cell %q: %v", directory, err)
	}

	return c
}

func (c cell) described(t *testing.T, directory string) []byte {
	t.Helper()

	if c.OpenAPI.SpecPath == "" {
		return nil
	}

	return []byte(Read(t, directory, c.OpenAPI.SpecPath))
}

func GenerateCell(t *testing.T, root, name string) (map[string]string, error) {
	t.Helper()

	directory := filepath.Join("src", name)
	c := readCell(t, root, directory)
	files := map[string]string{}
	cellDir := filepath.Join(root, directory)

	switch c.Kind {
	case "rest":
		emitted, err := restrust.Generate([]byte(Read(t, cellDir, c.OpenAPI.SpecPath)), restrust.Options{SrcDir: cellDir, Layout: c.Layout})
		for _, f := range emitted {
			files[filepath.Join(directory, f.Path)] = f.Content
		}

		return files, err
	case "grpc":
		emitted, err := grpcrust.Generate([]byte(Read(t, cellDir, c.Proto.SpecPath)), grpcrust.Options{SrcDir: cellDir, Layout: c.Layout})
		for _, f := range emitted {
			files[filepath.Join(directory, f.Path)] = f.Content
		}

		return files, err
	case "udp":
		emitted, err := udprust.Generate([]byte(Read(t, cellDir, c.Proto.SpecPath)), udprust.Options{SrcDir: cellDir, Layout: c.Layout})
		for _, f := range emitted {
			files[filepath.Join(directory, f.Path)] = f.Content
		}

		return files, err
	case "tui":
		emitted, err := tuirust.Generate([]byte(Read(t, cellDir, c.Wiring.SpecPath)), tuirust.Options{SrcDir: cellDir, Layout: c.Layout})
		for _, f := range emitted {
			files[filepath.Join(directory, f.Path)] = f.Content
		}

		return files, err
	case lsprust.Kind:
		emitted, err := lsprust.Generate([]byte(Read(t, cellDir, c.Wiring.SpecPath)), lsprust.Options{
			Program: c.Name, SrcDir: cellDir, Layout: c.Layout, OpenAPI: c.described(t, cellDir),
		})
		for _, f := range emitted {
			files[filepath.Join(directory, f.Path)] = f.Content
		}

		return files, err
	case "cli":
		commands := ""
		if c.Wiring.SpecPath != "" {
			commands = Read(t, cellDir, c.Wiring.SpecPath)
		}

		emitted, err := clirust.Generate([]byte(commands), clirust.Options{
			Tool: c.Name, Description: c.Description, SrcDir: cellDir, Layout: c.Layout,
		})
		for _, f := range emitted {
			files[filepath.Join(directory, f.Path)] = f.Content
		}

		return files, err
	default:
		t.Fatalf("the cell %s has the kind %q, which this helper cannot generate", name, c.Kind)

		return nil, nil
	}
}

func GenerateRoot(t *testing.T, root string) (map[string]string, error) {
	t.Helper()

	c := readCell(t, root, "")

	cells, err := program.CellsFromLayout(c.Layout)
	if err != nil {
		return nil, err
	}

	emitted, err := hexrust.Generate(hexrust.Options{
		Service: c.Name, SrcDir: root, Cells: cells, Wiring: []byte(Read(t, root, c.Wiring.SpecPath)), OpenAPI: c.described(t, root),
		Version: c.Version, Description: c.Description,
	})
	files := map[string]string{}

	for _, f := range emitted {
		files[f.Path] = f.Content
	}

	return files, err
}

func Build(t *testing.T, root string) map[string]string {
	t.Helper()

	c := readCell(t, root, "")
	built := map[string]string{}

	keep := func(files map[string]string) {
		for path, content := range files {
			built[path] = content
			Write(t, root, path, content)
		}
	}

	cells, err := program.CellsFromLayout(c.Layout)
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range cells {
		if _, err := os.Stat(filepath.Join(root, "src", name, program.CellConfigFile)); err != nil {
			continue
		}

		files, err := GenerateCell(t, root, name)
		if err != nil {
			t.Fatalf("generating the cell %s: %v", name, err)
		}

		keep(files)
	}

	files, err := GenerateRoot(t, root)
	if err != nil {
		t.Fatalf("generating the root: %v", err)
	}

	keep(files)

	keys, err := configgen.FromOpenAPI([]byte(files[hexrust.ConfigSpecFile]), c.Name)
	if err != nil {
		t.Fatalf("reading the config spec: %v", err)
	}

	loader, err := configgen.Emit(configgen.LangRust, "config", keys)
	if err != nil {
		t.Fatalf("generating the config loader: %v", err)
	}

	keep(map[string]string{filepath.Join("src/config", loader.Path): loader.Content})

	if _, err := os.Stat(filepath.Join(root, testsDirectory, program.CellConfigFile)); err == nil {
		vectors, err := GenerateVectors(t, root)
		if err != nil {
			t.Fatalf("generating the vectors: %v", err)
		}

		keep(vectors)
	}

	return built
}

func GenerateVectors(t *testing.T, root string) (map[string]string, error) {
	t.Helper()

	c := readCell(t, root, testsDirectory)
	directory := filepath.Join(root, testsDirectory)
	file, err := vectorsrust.Generate([]byte(Read(t, directory, c.Wiring.SpecPath)), vectorsrust.Options{Service: c.Name, SrcDir: directory})

	return map[string]string{filepath.Join(testsDirectory, file.Path): file.Content}, err
}

func CheckLayers(t *testing.T, root string) {
	t.Helper()

	cargotest.ShareLibraries(t, root, "layer-check")

	failures, err := layercheck.Check(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}

	if len(failures) != 0 {
		t.Fatalf("a layer uses another layer: %+v", failures)
	}

	findings, err := goldenpath.Check(goldenpath.Options{Layout: goldenpath.LayoutRust, RootDir: root})
	if err != nil {
		t.Fatal(err)
	}

	if len(findings) != 0 {
		t.Fatalf("goldenpath-lint refuses the program: %+v", findings)
	}
}

func WaitingTimes(printed, line string, maxConcurrentCalls int) []time.Duration {
	form := regexp.MustCompile(regexp.QuoteMeta(line) + fmt.Sprintf(`\. The call waited (\d+\.\d)s of this time for a free place, because maxConcurrentCalls is %d\n`, maxConcurrentCalls))
	times := []time.Duration{}

	for _, found := range form.FindAllStringSubmatch(printed, -1) {
		seconds, _ := strconv.ParseFloat(found[1], 64)
		times = append(times, time.Duration(seconds*float64(time.Second)))
	}

	return times
}

func SameWithoutTheLicense(generated, committed string) bool {
	return withoutTheLicense(generated) == withoutTheLicense(committed)
}

func withoutTheLicense(text string) string {
	mark, body, _ := strings.Cut(text, "\n")
	comment, _, _ := strings.Cut(mark, " ")

	exactLicense := strings.ReplaceAll(regexp.QuoteMeta(license), "YEAR", `\d{4}`)
	exactLicense = strings.ReplaceAll(exactLicense, "#", regexp.QuoteMeta(comment))
	body = regexp.MustCompile("^"+exactLicense).ReplaceAllString(body, "")

	return mark + "\n" + strings.TrimLeft(body, "\n")
}

func Cargo(t *testing.T, root, targetDir string, arguments ...string) (string, error) {
	t.Helper()

	cargotest.ShareLibraries(t, root, arguments[0])

	command := exec.Command("cargo", arguments...)
	command.Dir = root
	command.Env = append(slices.Clone(os.Environ()), "CARGO_TARGET_DIR="+targetDir)

	out, err := command.CombinedOutput()

	return string(out), err
}

func MustCargo(t *testing.T, root, targetDir string, arguments ...string) string {
	t.Helper()

	out, err := Cargo(t, root, targetDir, arguments...)
	if err != nil {
		t.Fatalf("cargo %s: %v\n%s", strings.Join(arguments, " "), err, out)
	}

	return out
}

func Install(t *testing.T, root, lockFile string, command ...string) {
	t.Helper()

	install := exec.Command(command[0], command[1:]...)
	install.Dir = root

	if output, err := install.CombinedOutput(); err != nil {
		t.Fatalf("installing the packages of %s with %q: %v\nthe test needs these packages, and a machine that does not have them in its cache needs a network\n%s", lockFile, command, err, output)
	}
}
