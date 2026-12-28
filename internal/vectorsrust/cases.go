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
	"unicode/utf8"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const CasesFile = "zz_generated_cases.rs"

//go:embed cases.rs.tmpl
var casesText string

var casesTmpl = template.Must(template.New("cases").Funcs(template.FuncMap{
	"quote": configgen.Quote,
	"bytes": quoteBytes,
	"held":  func(text *string) string { return quoteBytes(*text) },
	"modes": modesOf,

	"action":        actionOf,
	"answer":        func(s vectorcase.Step) string { return textsOf(s.Answer()) },
	"findings":      findingsOf,
	"otherFindings": otherFindingsOf,
	"title":         func(s vectorcase.Step) string { return configgen.Quote(s.Title()) },
}).Funcs(rustlayers.TemplateFunctions).Parse(casesText + `{{ define "editor" }}` + editorText + `{{ end }}`))

func quoteBytes(text string) string {
	var b strings.Builder

	for i := range len(text) {
		if text[i] < utf8.RuneSelf {
			quoted := configgen.Quote(text[i : i+1])
			b.WriteString(quoted[1 : len(quoted)-1])
		} else {
			fmt.Fprintf(&b, `\x%02x`, text[i])
		}
	}

	return `b"` + b.String() + `"`
}

func modesOf(modes map[string]string) string {
	entries := make([]string, 0, len(modes))
	for _, path := range slices.Sorted(maps.Keys(modes)) {
		entries = append(entries, fmt.Sprintf("(%s, 0o%s)", configgen.Quote(path), modes[path]))
	}

	return strings.Join(entries, ", ")
}

func GenerateCases(doc []byte, opts Options) (File, error) {
	crateDir := filepath.Join(opts.SrcDir, "..")

	tool, err := vectorcase.ToolOf(crateDir, goldenpath.CommandsOfRust)
	if err != nil {
		return File{}, refusal.InAnotherFile(err)
	}

	if err := checkPathOfTheCases(opts.SrcDir); err != nil {
		return File{}, err
	}

	cases, err := vectorcase.Read(doc, tool)
	if err != nil {
		return File{}, fmt.Errorf("reading %s: %w", vectorcase.Path, err)
	}

	if at := slices.IndexFunc(cases, vectorcase.Case.IsAStory); at != -1 {
		return File{}, refusal.At(fmt.Errorf("line %d: case %q: only the runner e2e-test-runner plays steps, so use this runner for the stage and remove the cell e2e", cases[at].Line, cases[at].Name), cases[at].Name, "steps")
	}

	if err := checkCargoExample(crateDir, opts.SrcDir); err != nil {
		return File{}, err
	}

	if err := checkCratesOfTheEditor(crateDir, cases); err != nil {
		return File{}, err
	}

	places, stateDir := vectorcase.PlacesOf(tool)

	var out bytes.Buffer
	if err := casesTmpl.Execute(&out, map[string]any{
		"Header":      header,
		"Tool":        tool.Tool.Name,
		"Crate":       rustname.Snake(tool.Tool.Name),
		"Places":      places,
		"StateDir":    stateDir,
		"Undeclared":  vectorcase.UndeclaredBy(tool),
		"KeepsRecord": tool.KeepsRecord,
		"Cases":       cases,
		"HasEditor":   hasAnEditor(cases),
	}); err != nil {
		return File{}, fmt.Errorf("rendering the cases: %w", err)
	}

	return File{Path: CasesFile, Content: out.String()}, nil
}

func checkPathOfTheCases(srcDir string) error {
	directory, err := filepath.Abs(srcDir)
	if err != nil {
		return fmt.Errorf("resolving %q: %w", srcDir, err)
	}

	source, err := os.ReadFile(filepath.Join(directory, cellConfigFile))
	if err != nil {
		return fmt.Errorf("reading the path of the cases: %w", err)
	}

	var config struct {
		Wiring specPath `json:"wiring"`
	}
	if err := yaml12.Decode(source, &config); err != nil {
		return fmt.Errorf("parsing %s: %w", cellConfigFile, err)
	}

	if filepath.Join(directory, config.Wiring.SpecPath) == filepath.Join(filepath.Dir(directory), vectorcase.Path) {
		return nil
	}

	return refusal.In(refusal.Config, fmt.Errorf("reading the cases: wiring.specPath names %s, and the coverage linter reads only %s, so name this file", config.Wiring.SpecPath, vectorcase.Path), "wiring", "specPath")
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
