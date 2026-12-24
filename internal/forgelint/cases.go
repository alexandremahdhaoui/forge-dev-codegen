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

package forgelint

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	document "gopkg.in/yaml.v3"
	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clirust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type coverage struct {
	tool     clirust.Declaration
	cases    []vectorcase.Case
	kinds    portkinds.Table
	findings []Finding
}

type example struct {
	name   string
	words  []string
	files  []vectorcase.File
	stdout string
	stderr string
	writes string
}

func CheckCases(rootDir string) ([]Finding, error) {
	findings := []Finding{}

	for _, cell := range cellNames(rootDir) {
		tool, declared, err := clirust.ReadCell(rootDir, cell)
		if err != nil {
			return nil, err
		}

		if !declared {
			continue
		}

		c := coverage{tool: tool}

		if c.cases, err = casesOf(rootDir, tool); err != nil {
			return nil, err
		}

		if c.kinds, err = portkinds.Embedded(); err != nil {
			return nil, fmt.Errorf("loading the port kinds: %w", err)
		}

		if err := c.check(); err != nil {
			return nil, err
		}

		findings = append(findings, c.findings...)
	}

	return findings, nil
}

func casesOf(rootDir string, tool clirust.Declaration) ([]vectorcase.Case, error) {
	doc, err := os.ReadFile(filepath.Join(rootDir, vectorcase.Path))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("reading the cases: %w", err)
	}

	cases, err := vectorcase.Read(doc, tool)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", vectorcase.Path, err)
	}

	return cases, nil
}

func (c *coverage) check() error {
	var root document.Node
	if err := document.Unmarshal(c.tool.Source, &root); err != nil {
		return fmt.Errorf("reading the places in %s: %w", c.tool.Path, err)
	}

	sections := fieldsOf(root.Content[0])

	for _, parameter := range fieldsOf(sections["parameters"].value).inOrder() {
		c.checkParameter(parameter)
	}

	for _, command := range fieldsOf(sections["commands"].value).inOrder() {
		if err := c.checkCommand(command); err != nil {
			return err
		}
	}

	messages := fieldsOf(sections["errors"].value)

	for _, declared := range c.tool.Errors {
		c.checkError(messages[declared.Name], declared)
	}

	slices.SortStableFunc(c.findings, func(a, b Finding) int { return comparePlaces(a.Path, b.Path) })

	return nil
}

func comparePlaces(a, b string) int {
	var lineA, lineB, columnA, columnB int

	_, _ = fmt.Sscanf(a[strings.Index(a, ":"):], ":%d:%d", &lineA, &columnA)
	_, _ = fmt.Sscanf(b[strings.Index(b, ":"):], ":%d:%d", &lineB, &columnB)

	if lineA != lineB {
		return lineA - lineB
	}

	return columnA - columnB
}

type field struct {
	key   *document.Node
	value *document.Node
}

type fields map[string]field

func fieldsOf(node *document.Node) fields {
	found := fields{}

	if node == nil || node.Kind != document.MappingNode {
		return found
	}

	for i := 0; i < len(node.Content); i += 2 {
		found[node.Content[i].Value] = field{key: node.Content[i], value: node.Content[i+1]}
	}

	return found
}

func (f fields) inOrder() []field {
	return slices.SortedFunc(maps.Values(f), func(a, b field) int { return a.key.Line - b.key.Line })
}

func (c *coverage) report(at *document.Node, what, why string, e example) {
	c.findings = append(c.findings, Finding{
		Rule: "forge-lint-case-missing",
		Path: fmt.Sprintf("%s:%d:%d", c.tool.Path, at.Line, at.Column),
		Message: fmt.Sprintf("no case proves the %s\n    %s\n    Add this case to %s and replace every text between < and >:\n\n%s",
			what, why, vectorcase.Path, e.text()),
	})
}

func (c *coverage) successful(command string) []vectorcase.Case {
	return slices.DeleteFunc(slices.Clone(c.cases), func(o vectorcase.Case) bool {
		return !o.Succeeds() || (command != "" && o.Run[0] != command)
	})
}

func (c *coverage) key(name string) configgen.Key {
	return c.tool.Keys[slices.IndexFunc(c.tool.Keys, func(k configgen.Key) bool { return k.Name == name })]
}

func (c *coverage) reads(command, parameter string) bool {
	entry, _ := c.tool.Tool.Command(command)

	return slices.Contains(entry.Parameters, parameter)
}

func (c *coverage) checkCommand(command field) error {
	name := command.key.Value

	if len(c.successful(name)) == 0 {
		c.report(command.key, "command "+name,
			"Only a successful run of the real program shows that the command works.",
			c.exampleOf(name, "runs"))
	}

	ports := fieldsOf(command.value)["ports"].value
	if ports == nil {
		return nil
	}

	for _, node := range ports.Content {
		if node.Kind != document.MappingNode {
			continue
		}

		var port struct {
			Kind string            `yaml:"kind"`
			Spec map[string]string `yaml:"spec"`
		}
		if err := node.Decode(&port); err != nil {
			return fmt.Errorf("reading a port of the command %s: %w", name, err)
		}

		c.checkChange(node, name, portkinds.CommandPort{Kind: port.Kind, Settings: port.Spec})
	}

	return nil
}

func (c *coverage) checkChange(at *document.Node, command string, port portkinds.CommandPort) {
	words := c.kinds.ShownWords(port)
	if len(words) == 0 {
		return
	}

	shows := func(o vectorcase.Case) bool {
		return slices.ContainsFunc(words, func(text string) bool { return strings.Contains(o.Stdout, text) })
	}

	if slices.ContainsFunc(c.successful(command), shows) {
		return
	}

	e := c.exampleOf(command, "performs_"+rustname.Snake(port.Kind))
	e.stdout = words[0] + "<the rest of the list>\nDone\n"

	settings := []string{}

	for _, setting := range slices.Sorted(maps.Keys(port.Settings)) {
		parameter := port.Settings[setting]
		settings = append(settings, parameter)

		if strings.Contains(words[0], "{"+parameter+"}/") {
			e.writes = parameter
		}

		if !c.tool.IsDirectory(parameter) {
			e.files = append(e.files, c.fileOf(parameter))
		}
	}

	c.report(at, fmt.Sprintf("change %s in %s of the command %s", port.Kind, strings.Join(settings, " and "), command),
		"Only a successful run that lists the change shows that the program performs it and changes nothing else.", e)
}

func (c *coverage) checkParameter(parameter field) {
	name := parameter.key.Value
	key := c.key(name)

	command := ""

	for _, entry := range c.tool.Tool.Commands {
		if command == "" && slices.Contains(entry.Parameters, name) {
			command = entry.Name
		}
	}

	if key.Type == configgen.TypeEnum {
		c.checkValues(fieldsOf(parameter.value)["enum"].value.Content, key, command)

		return
	}

	proves := func(o vectorcase.Case) bool { return c.reads(o.Run[0], name) && c.provesParameter(o, key) }

	if slices.ContainsFunc(c.successful(""), proves) {
		return
	}

	e := c.exampleOf(command, "reads_"+rustname.Snake(name))

	switch {
	case key.ConfigFile && key.Required:
	case c.tool.IsPlace(name) || key.ConfigFile:
		e.files = append(e.files, c.fileOf(name))
	case !key.Required:
		e.words = append(e.words, wordOf(key))
	}

	c.report(parameter.key, "parameter "+name, whyOf(c.tool.IsPlace(name), key), e)
}

func (c *coverage) checkValues(values []*document.Node, key configgen.Key, command string) {
	name := key.Name

	for _, value := range values {
		uses := func(o vectorcase.Case) bool {
			used, given := c.valueIn(o, key)
			if !given {
				used = key.Default
			}

			return c.reads(o.Run[0], name) && strings.EqualFold(used, value.Value)
		}

		if slices.ContainsFunc(c.successful(""), uses) {
			continue
		}

		e := c.exampleOf(command, "reads_"+rustname.Snake(name)+"_"+rustname.Snake(value.Value))
		e.words = append(slices.DeleteFunc(e.words, func(word string) bool { return strings.HasPrefix(word, "--"+key.Flag+"=") }), "--"+key.Flag+"="+value.Value)

		c.report(value, fmt.Sprintf("value %s of the parameter %s", value.Value, name),
			"Only a successful run with this value shows what the value does.", e)
	}
}

func whyOf(place bool, key configgen.Key) string {
	switch {
	case place:
		return "Only a successful run with a file in this place shows that the command uses the place."
	case key.ConfigFile:
		return "Only a successful run with this file shows that the command reads the file."
	case key.Required:
		return "Only a successful run with a value shows that the command reads the parameter."
	default:
		return "Only a successful run with another value than the default shows that the command reads the parameter."
	}
}

func (c *coverage) checkError(at field, declared clirust.DeclaredError) {
	refuses := func(o vectorcase.Case) bool { return !o.Succeeds() && declared.Matches(o.Stderr) }

	if slices.ContainsFunc(c.cases, refuses) {
		return
	}

	own := slices.IndexFunc(c.tool.Tool.Commands, func(entry cellmanifest.Command) bool { return entry.Preview == "" })

	e := c.exampleOf(c.tool.Tool.Commands[own].Name, "refuses_"+rustname.Snake(declared.Name))
	e.stdout = ""
	e.stderr = c.tool.Tool.Name + ": <the action>: " + strings.NewReplacer("{", "<", "}", ">").Replace(declared.Message) + "\n"

	c.report(at.key, "error "+declared.Name,
		"Only a run that ends with this error shows that a command refuses. Pick the command that refuses.", e)
}

func (c *coverage) provesParameter(o vectorcase.Case, key configgen.Key) bool {
	files := c.filesOf(o)

	if key.ConfigFile {
		_, held := files[c.configFileOf(o)]

		return held
	}

	if c.tool.IsPlace(key.Name) {
		mark := "{" + key.Name + "}"

		for path := range files {
			if path == key.Name || strings.HasPrefix(path, key.Name+"/") {
				return true
			}
		}

		return slices.ContainsFunc(append([]string{o.Stdout}, o.Run...), func(text string) bool { return strings.Contains(text, mark) })
	}

	value, given := c.valueIn(o, key)

	return given && (key.Required || value != defaultOf(key))
}

func defaultOf(key configgen.Key) string {
	switch key.Type {
	case configgen.TypeList:
		return strings.Join(key.DefaultList, ",")
	case configgen.TypeMap:
		return textOf(key.DefaultMap)
	default:
		return key.Default
	}
}

func textOf[V any](entries map[string]V) string {
	parts := []string{}
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		parts = append(parts, fmt.Sprintf("%s=%v", name, entries[name]))
	}

	return strings.Join(parts, ",")
}

func (c *coverage) filesOf(o vectorcase.Case) map[string]string {
	files := map[string]string{}

	if o.After != "" {
		at := slices.IndexFunc(c.cases, func(earlier vectorcase.Case) bool { return earlier.Name == o.After })
		files = c.filesOf(c.cases[at])
	}

	for _, file := range o.Files {
		files[file.Path] = file.Text
	}

	for _, change := range o.Changed {
		if change.Text == nil {
			delete(files, change.Path)
		} else {
			files[change.Path] = *change.Text
		}
	}

	return files
}

func (c *coverage) valueIn(o vectorcase.Case, key configgen.Key) (string, bool) {
	given := flagsOf(o.Run[1:], key)
	if len(given) > 0 {
		return strings.Join(given, ","), true
	}

	var entries map[string]any
	if err := yaml.Unmarshal([]byte(c.filesOf(o)[c.configFileOf(o)]), &entries); err != nil {
		return "", false
	}

	switch held := entries[key.Name].(type) {
	case nil:
		return "", false
	case []any:
		parts := make([]string, 0, len(held))
		for _, part := range held {
			parts = append(parts, fmt.Sprint(part))
		}

		return strings.Join(parts, ","), true
	case map[string]any:
		return textOf(held), true
	default:
		return fmt.Sprint(held), true
	}
}

func flagsOf(words []string, key configgen.Key) []string {
	flag := "--" + key.Flag
	given := []string{}

	for i, word := range words {
		if value, found := strings.CutPrefix(word, flag+"="); found {
			given = append(given, value)
		}

		if word != flag {
			continue
		}

		if key.Type == configgen.TypeBool {
			given = append(given, "true")
		} else if i+1 < len(words) {
			given = append(given, words[i+1])
		}
	}

	return given
}

func (c *coverage) configFileOf(o vectorcase.Case) string {
	at := slices.IndexFunc(c.tool.Keys, func(k configgen.Key) bool { return k.ConfigFile })
	if at == -1 {
		return ""
	}

	path := c.tool.Keys[at].Default
	if given := flagsOf(o.Run[1:], c.tool.Keys[at]); len(given) > 0 {
		path = given[len(given)-1]
	}

	return pathOf(path)
}

func pathOf(text string) string {
	return strings.NewReplacer("{", "", "}", "").Replace(text)
}

func (c *coverage) fileOf(parameter string) vectorcase.File {
	key := c.key(parameter)

	switch {
	case key.ConfigFile && key.Default == "":
		return vectorcase.File{Path: c.firstDirectory() + "/<name of a file>", Text: "<parameter>: <value>\n"}
	case key.ConfigFile:
		return vectorcase.File{Path: pathOf(key.Default), Text: "<parameter>: <value>\n"}
	case c.tool.IsDirectory(parameter):
		return vectorcase.File{Path: parameter + "/<name of a file>", Text: "<text of the file>\n"}
	default:
		return vectorcase.File{Path: parameter, Text: "#!/bin/sh\n<the lines that answer like the program>\n"}
	}
}

func (c *coverage) firstDirectory() string {
	at := slices.IndexFunc(c.tool.Keys, func(k configgen.Key) bool { return c.tool.IsDirectory(k.Name) })
	if at == -1 {
		return "<a parameter with format: directory>"
	}

	return c.tool.Keys[at].Name
}

func (c *coverage) exampleOf(command, does string) example {
	entry, _ := c.tool.Tool.Command(command)
	e := example{name: rustname.Snake(command) + "_" + does, words: []string{command}, stdout: "<the output of the command>\n"}

	for _, name := range entry.Parameters {
		key := c.key(name)

		switch {
		case !key.Required || c.tool.IsPlace(name):
		case key.ConfigFile:
			e.words = append(e.words, "--"+key.Flag+"={"+c.firstDirectory()+"}/<name of a file>")
			e.files = append(e.files, c.fileOf(name))
		default:
			e.words = append(e.words, wordOf(key))
		}
	}

	if entry.Changes {
		e.words = append(e.words, "--yes")
	}

	return e
}

func wordOf(key configgen.Key) string {
	switch key.Type {
	case configgen.TypeBool:
		return fmt.Sprintf("--%s=%t", key.Flag, key.Default != "true")
	case configgen.TypeEnum:
		other := slices.IndexFunc(key.Values, func(value string) bool { return value != key.Default })

		return "--" + key.Flag + "=" + key.Values[max(other, 0)]
	case configgen.TypeMap:
		return "--" + key.Flag + "=<name>=<text>"
	case configgen.TypeInt:
		return "--" + key.Flag + "=<number>"
	case configgen.TypeDuration:
		return "--" + key.Flag + "=<duration>"
	default:
		return "--" + key.Flag + "=<text>"
	}
}

func (e example) text() string {
	lines := []string{e.name + ":"}

	if len(e.files) > 0 {
		lines = append(lines, "  files:")
	}

	for _, file := range e.files {
		lines = append(lines, "    "+file.Path+": "+configgen.Quote(file.Text))
	}

	words := make([]string, 0, len(e.words))
	for _, word := range e.words {
		words = append(words, configgen.Quote(word))
	}

	lines = append(lines, "  run: ["+strings.Join(words, ", ")+"]", "  expect:")

	if e.stderr != "" {
		lines = append(lines, "    exit: 1", "    stderr: "+configgen.Quote(e.stderr))
	}

	if e.stdout != "" {
		lines = append(lines, "    stdout: "+configgen.Quote(e.stdout))
	}

	if e.writes != "" {
		lines = append(lines, "    files:", "      "+e.writes+"/<name of a file>: \"<text of the file>\\n\"")
	}

	return strings.Join(lines, "\n") + "\n"
}

func checkCasesRunInTheSandbox(rootDir string, tests []entry) []Finding {
	if _, err := os.Stat(filepath.Join(rootDir, vectorcase.Path)); err != nil {
		return nil
	}

	for _, stage := range tests {
		args, _ := stage.Spec["args"].([]any)
		if stage.Spec["command"] != "bwrap" || len(args) == 0 {
			continue
		}

		if program, _ := args[len(args)-1].(string); strings.HasSuffix(program, "/examples/cases") {
			return nil
		}
	}

	return []Finding{{
		Rule:    "forge-lint-cases-outside-of-the-sandbox",
		Path:    vectorcase.Path,
		Message: "no test stage of forge.yaml starts bwrap with the program examples/cases, copy the stage from docs/usage.md of vectors-rust",
	}}
}
