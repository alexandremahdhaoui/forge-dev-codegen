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

package vectorsrust

import (
	"bytes"
	_ "embed"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clirust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const CasesFile = "zz_generated_cases.rs"

type CasesOptions struct {
	SrcDir string
	Cell   string
}

type casePlace struct {
	Name      string
	Variable  string
	Directory bool
}

//go:embed cases.rs.tmpl
var casesText string

var casesTmpl = template.Must(template.New("cases").Funcs(template.FuncMap{
	"quote": configgen.Quote,
	"text":  func(text *string) string { return configgen.Quote(*text) },
	"modes": modesOf,
}).Funcs(rustlayers.TemplateFunctions).Parse(casesText))

func modesOf(modes map[string]string) string {
	entries := make([]string, 0, len(modes))
	for _, path := range slices.Sorted(maps.Keys(modes)) {
		entries = append(entries, fmt.Sprintf("(%s, 0o%s)", configgen.Quote(path), modes[path]))
	}

	return strings.Join(entries, ", ")
}

func GenerateCases(doc []byte, opts CasesOptions) (File, error) {
	if opts.Cell == "" {
		opts.Cell = clirust.DefaultCell
	}

	crateDir := filepath.Join(opts.SrcDir, "..")

	tool, declared, err := clirust.ReadCell(crateDir, opts.Cell)
	if err != nil {
		return File{}, err
	}

	if !declared {
		return File{}, fmt.Errorf("reading the command cell: src/%s declares no commands, its forge-dev.yaml needs kind: cli and wiring.specPath", opts.Cell)
	}

	if held, err := os.ReadFile(filepath.Join(crateDir, vectorcase.Path)); err != nil || !bytes.Equal(held, doc) {
		return File{}, fmt.Errorf("reading the cases: wiring.specPath names another file than %s, and the coverage linter reads only this file", vectorcase.Path)
	}

	cases, err := vectorcase.Read(doc, tool)
	if err != nil {
		return File{}, fmt.Errorf("reading %s: %w", vectorcase.Path, err)
	}

	if err := checkCargoExample(crateDir, opts.SrcDir); err != nil {
		return File{}, err
	}

	places, stateDir := casePlacesOf(tool)

	var out bytes.Buffer
	if err := casesTmpl.Execute(&out, map[string]any{
		"Header":      header,
		"Tool":        tool.Tool.Name,
		"Crate":       rustname.Snake(tool.Tool.Name) + "::" + opts.Cell,
		"Places":      places,
		"StateDir":    stateDir,
		"KeepsRecord": tool.KeepsRecord,
		"Cases":       cases,
	}); err != nil {
		return File{}, fmt.Errorf("rendering the cases: %w", err)
	}

	return File{Path: CasesFile, Content: out.String()}, nil
}

func casePlacesOf(tool clirust.Declaration) (places []casePlace, stateDir string) {
	for _, key := range tool.Keys {
		if !tool.IsPlace(key.Name) {
			continue
		}

		if tool.IsAddedByTheGenerator(key.Name) {
			stateDir = key.Name
		}

		places = append(places, casePlace{Name: key.Name, Variable: key.Env, Directory: tool.IsDirectory(key.Name)})
	}

	return places, stateDir
}

func checkCargoExample(crateDir, srcDir string) error {
	absolute, err := filepath.Abs(srcDir)
	if err != nil {
		return fmt.Errorf("resolving %q: %w", srcDir, err)
	}

	manifest, err := os.ReadFile(filepath.Join(crateDir, "Cargo.toml"))
	if err != nil {
		return fmt.Errorf("checking the example of the cases: %w", err)
	}

	line := fmt.Sprintf("path = %q", filepath.Base(absolute)+"/"+CasesFile)

	for _, found := range strings.Split(string(manifest), "\n") {
		if strings.TrimSpace(found) == line {
			return nil
		}
	}

	return fmt.Errorf("cargo does not build the cases, add these lines to Cargo.toml:\n[[example]]\nname = \"cases\"\n%s", line)
}
