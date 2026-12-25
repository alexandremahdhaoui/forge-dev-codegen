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

package skilllint

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	codegen "github.com/alexandremahdhaoui/forge-dev-codegen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/lsprust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
)

type Options struct {
	RootDir                  string
	NamesOfOtherRepositories []string
}

type Finding struct {
	Path    string
	Line    int
	Message string
}

var readers = map[string]func(doc []byte, program *controllers.Spec) error{
	"cli.yaml": func(doc []byte, program *controllers.Spec) error {
		if _, err := commands.Read(doc, "example", *program); err != nil {
			return fmt.Errorf("beside the example of %s above it: %w", controllers.File, err)
		}

		return nil
	},
	"controllers.yaml": func(doc []byte, program *controllers.Spec) error {
		read, err := controllers.Parse(doc)
		*program = read

		return err
	},
	"lsp.yaml": func(doc []byte, _ *controllers.Spec) error {
		_, err := lsprust.KindsOf(doc)

		return err
	},
	"wiring.yaml": func(doc []byte, _ *controllers.Spec) error {
		_, err := hexrust.ParseWiring(doc)

		return err
	},
}

func Check(options Options) ([]Finding, error) {
	skills, err := filepath.Glob(filepath.Join(options.RootDir, "skills", "*", "SKILL.md"))
	if err != nil {
		return nil, fmt.Errorf("listing the skills of %q: %w", options.RootDir, err)
	}

	if len(skills) == 0 {
		return nil, fmt.Errorf("%q holds no skills/NAME/SKILL.md", options.RootDir)
	}

	names, err := namesOfTheCode()
	if err != nil {
		return nil, err
	}

	for _, name := range options.NamesOfOtherRepositories {
		names.known[name] = true
	}

	var findings []Finding

	hasTree := false

	for _, skill := range skills {
		content, err := os.ReadFile(skill)
		if err != nil {
			return nil, fmt.Errorf("reading a skill: %w", err)
		}

		relative, err := filepath.Rel(options.RootDir, skill)
		if err != nil {
			return nil, fmt.Errorf("finding the place of %q: %w", skill, err)
		}

		r := reader{names: names, path: filepath.ToSlash(relative)}
		r.read(string(content))

		findings = append(findings, r.findings...)
		hasTree = hasTree || r.hasTree
	}

	if !hasTree {
		findings = append(findings, Finding{
			Path:    "skills",
			Line:    1,
			Message: "no skill shows the tree of the layout, one block needs a line for each directory and each spec file",
		})
	}

	return findings, nil
}

type names struct {
	known   map[string]bool
	engines []string
}

var (
	keyRe     = regexp.MustCompile("(?:json|yaml):\"([\\w-]+)")
	literalRe = regexp.MustCompile(`"([a-z][\w-]*)"`)
)

func namesOfTheCode() (names, error) {
	n := names{known: map[string]bool{}}

	err := fs.WalkDir(codegen.Source, ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.HasSuffix(file, "_test.go") {
			return err
		}

		if path.Base(file) == "forge-dev.yaml" {
			n.engines = append(n.engines, path.Base(path.Dir(file)))

			return nil
		}

		content, err := codegen.Source.ReadFile(file)
		if err != nil {
			return err
		}

		for _, expression := range []*regexp.Regexp{keyRe, literalRe} {
			for _, found := range expression.FindAllStringSubmatch(string(content), -1) {
				n.known[found[1]] = true
			}
		}

		return nil
	})
	if err != nil {
		return names{}, fmt.Errorf("reading the names of the code: %w", err)
	}

	kinds, err := portkinds.Embedded()
	if err != nil {
		return names{}, fmt.Errorf("reading the port kinds: %w", err)
	}

	for _, name := range slices.Concat(n.engines, kinds.Names()) {
		n.known[name] = true
	}

	for _, feature := range rustlayers.Features {
		n.known[feature.Name] = true
	}

	return n, nil
}

type reader struct {
	names
	path     string
	program  controllers.Spec
	findings []Finding
	hasTree  bool
}

func (r *reader) report(line int, message string) {
	r.findings = append(r.findings, Finding{Path: r.path, Line: line, Message: message})
}

const fence = "```"

var inlineCodeRe = regexp.MustCompile("`([^`]+)`")

func (r *reader) read(text string) {
	lines := strings.Split(text, "\n")

	for index := 0; index < len(lines); index++ {
		line := lines[index]
		r.checkAddresses(index+1, line)

		if !strings.HasPrefix(line, fence) {
			for _, code := range inlineCodeRe.FindAllStringSubmatch(line, -1) {
				for _, word := range strings.Fields(code[1]) {
					r.checkPlace(index+1, word)
					r.checkName(index+1, word)
				}
			}

			continue
		}

		length := slices.IndexFunc(lines[index+1:], func(next string) bool { return strings.HasPrefix(next, fence) })
		if length == -1 {
			length = len(lines) - index - 1
		}

		r.readBlock(index+1, strings.TrimPrefix(line, fence), lines[index+1:index+1+length])

		index += length + 1
	}
}

func (r *reader) readBlock(line int, language string, block []string) {
	if language == "yaml" {
		r.checkExample(line, block)

		return
	}

	shown := map[string]bool{}

	for index, text := range block {
		r.checkAddresses(line+index+1, text)

		words := strings.Fields(text)
		for _, word := range words {
			r.checkPlace(line+index+1, word)
		}

		if len(words) > 0 {
			shown[words[0]] = true
		}
	}

	if !shown[goldenpath.DriverDirectory] || !shown[goldenpath.ControllerDirectory] {
		return
	}

	r.hasTree = true

	for _, file := range goldenpath.SpecFiles {
		if !shown[file] {
			r.report(line, "the tree leaves out "+file)
		}
	}

	for _, directory := range goldenpath.Directories {
		if !shown[directory.Path] {
			r.report(line, "the tree leaves out "+directory.Path+", "+directory.Holds)
		}
	}
}

func (r *reader) checkExample(line int, block []string) {
	if len(block) == 0 || !strings.HasPrefix(block[0], "# ") {
		r.report(line, "the example names no file, write the name as a comment in its first line")

		return
	}

	file := path.Base(strings.TrimPrefix(block[0], "# "))

	read, known := readers[file]
	if !known {
		files := slices.Sorted(maps.Keys(readers))
		last := len(files) - 1
		r.report(line, fmt.Sprintf("no reader checks an example of %s, the readers know %s and %s", file, strings.Join(files[:last], ", "), files[last]))

		return
	}

	if err := read([]byte(strings.Join(block, "\n")), &r.program); err != nil {
		r.report(line, fmt.Sprintf("the example does not fit the reader of %s: %v", file, err))
	}
}

var engineRe = regexp.MustCompile(`forge-dev-codegen/cmd/([\w-]+)`)

func (r *reader) checkAddresses(line int, text string) {
	for _, address := range engineRe.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(r.engines, address[1]) {
			r.report(line, "forge-dev-codegen has no engine "+address[1])
		}
	}
}

var placeholderRe = regexp.MustCompile(`<[^>]*>`)

func (r *reader) checkPlace(line int, word string) {
	place := strings.TrimRight(placeholderRe.ReplaceAllString(word, goldenpath.AnyName), "/.,")

	if fault := goldenpath.SpecFileFault(place); strings.Contains(place, "/") && fault != "" {
		r.report(line, fault)

		return
	}

	if path.Ext(place) != "" {
		place = path.Dir(place)
	}

	if fault := goldenpath.DirectoryFault(place); fault != "" {
		r.report(line, fault)
	}
}

var (
	kebabRe = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)+$`)
	camelRe = regexp.MustCompile(`^[a-z][a-z0-9]*[A-Z][A-Za-z0-9]*$`)
	keysRe  = regexp.MustCompile(`^[a-z][A-Za-z0-9]*(?:\.[a-z][A-Za-z0-9]*)+$`)
)

var extensions = []string{"go", "json", "lock", "md", "mod", "rs", "toml", "work", "yaml"}

func (r *reader) checkName(line int, word string) {
	const repair = ", correct the name or list it under namesOfOtherRepositories"

	parts := []string{strings.Trim(word, ",:;")}
	if keysRe.MatchString(parts[0]) {
		parts = strings.Split(parts[0], ".")
		if slices.Contains(extensions, parts[len(parts)-1]) {
			return
		}
	}

	for _, part := range parts {
		switch {
		case r.known[part]:
		case kebabRe.MatchString(part):
			r.report(line, part+" is no engine, no feature and no finding of forge-dev-codegen"+repair)
		case camelRe.MatchString(part) || len(parts) > 1:
			r.report(line, part+" is no port kind and no key of a generator"+repair)
		}
	}
}
