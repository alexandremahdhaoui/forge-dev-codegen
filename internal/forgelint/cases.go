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
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	document "gopkg.in/yaml.v3"
	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clirust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

var valueOfAMessage = regexp.MustCompile(`\{([A-Za-z0-9]+)\}`)

type coverage struct {
	controllers string
	tool        clirust.Declaration
	cases       []vectorcase.Case
	kinds       portkinds.Table
	findings    []Finding
}

type example struct {
	name      string
	after     string
	words     []string
	arguments []string
	files     []vectorcase.File
	stdout    string
	stderr    string
	writes    string
}

func CheckCases(rootDir string) ([]Finding, error) {
	findings := []Finding{}

	cells, err := filepath.Glob(filepath.Join(rootDir, goldenpath.DriverDirectory, "*", "forge-dev.yaml"))
	if err != nil {
		return nil, fmt.Errorf("listing the drivers of %q: %w", rootDir, err)
	}

	for _, cell := range cells {
		tool, declared, err := clirust.ReadCell(rootDir, filepath.Base(filepath.Dir(cell)))
		if err != nil {
			return nil, err
		}

		if !declared {
			continue
		}

		c := coverage{controllers: filepath.Join(rootDir, goldenpath.ControllerDirectory), tool: tool}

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
		Message: fmt.Sprintf("no case proves the %s\n    %s\n%s    Add this case to %s and replace every %s:\n\n%s",
			what, why, c.serverOf(e.words[0]), vectorcase.Path, vectorcase.OpenPart("..."), e.text()),
	})
}

func (c *coverage) serverOf(command string) string {
	entry, _ := c.tool.Tool.Command(command)
	if len(entry.Ports) == 0 {
		return ""
	}

	text := fmt.Sprintf("    The command %s also reads %s of the server, and these flags choose and fill it:\n", command, strings.Join(entry.Ports, " and "))

	for _, key := range c.tool.AddedByTheWiring(entry) {
		text += "      --" + key.Flag + ": " + key.Doc + "\n"
	}

	return text + "    A flag that names a file takes a file of the case, such as {homeDir}/server.db, and !!binary holds its bytes in base64.\n"
}

func (c *coverage) proving(command string) []vectorcase.Case {
	return slices.DeleteFunc(c.successful(""), func(o vectorcase.Case) bool {
		entry, _ := c.tool.Tool.Command(o.Command)

		return o.Command != command && entry.Preview != command
	})
}

func (c *coverage) commandsWhere(holds func(cellmanifest.Command) bool) []string {
	names := []string{}

	for _, entry := range c.tool.Tool.Commands {
		if holds(entry) {
			names = append(names, entry.Name)
		}
	}

	return names
}

func (c *coverage) successful(command string) []vectorcase.Case {
	return slices.DeleteFunc(slices.Clone(c.cases), func(o vectorcase.Case) bool {
		return !o.Succeeds() || (command != "" && o.Command != command)
	})
}

func (c *coverage) key(name string) configgen.Key {
	return c.tool.Keys[slices.IndexFunc(c.tool.Keys, func(k configgen.Key) bool { return k.Name == name })]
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
		return slices.ContainsFunc(words, func(text string) bool { return strings.Contains("\n"+o.Stdout, "\n"+text) })
	}

	if slices.ContainsFunc(c.successful(command), shows) {
		return
	}

	e := c.exampleOf(command, "performs_"+rustname.Snake(port.Kind))
	e.stdout = words[0] + vectorcase.OpenPart("the rest of the list") + "\nDone\n"

	settings := []string{}

	for _, setting := range slices.Sorted(maps.Keys(port.Settings)) {
		parameter := port.Settings[setting]
		settings = append(settings, parameter)

		if strings.Contains(words[0], "{"+parameter+"}/") {
			e.writes = parameter
		}

		if e.writes == parameter && strings.HasPrefix(words[0], "remove ") {
			e.after = vectorcase.OpenPart("the case that writes the file")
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

	listing := c.commandsWhere(func(entry cellmanifest.Command) bool {
		return slices.Contains(entry.Input, name) || slices.Contains(entry.Settings, name)
	})

	for _, command := range listing {
		c.checkUse(parameter, command, " of the command "+command, c.proving(command))
	}

	if len(listing) == 0 {
		accepting := c.commandsWhere(func(entry cellmanifest.Command) bool { return c.tool.Accepts(entry, name) })

		c.checkUse(parameter, accepting[0], "", c.successful(""))
	}
}

func (c *coverage) checkUse(parameter field, command, ofTheCommand string, runs []vectorcase.Case) {
	name := parameter.key.Value
	key := c.key(name)

	runs = slices.DeleteFunc(runs, func(o vectorcase.Case) bool {
		entry, _ := c.tool.Tool.Command(o.Command)

		return !c.tool.Accepts(entry, name)
	})

	if key.Type == configgen.TypeEnum {
		c.checkValues(fieldsOf(parameter.value)["enum"].value.Content, key, command, ofTheCommand, runs)

		return
	}

	if slices.ContainsFunc(runs, func(o vectorcase.Case) bool { return c.provesParameter(o, key) }) {
		return
	}

	e := c.exampleOf(command, "reads_"+rustname.Snake(name))

	switch {
	case key.ConfigFile && key.Required:
	case c.tool.IsPlace(name) || key.ConfigFile:
		e.files = append(e.files, c.fileOf(name))
	case !key.Required:
		c.give(&e, key, c.exampleValue(key))
	}

	c.report(parameter.key, "parameter "+name+ofTheCommand, whyOf(c.tool.IsPlace(name), key), e)
}

func (c *coverage) checkValues(values []*document.Node, key configgen.Key, command, ofTheCommand string, runs []vectorcase.Case) {
	name := key.Name

	for _, value := range values {
		uses := func(o vectorcase.Case) bool {
			used, given := c.valueIn(o, key)
			if !given {
				used = key.Default
			}

			return strings.EqualFold(used, value.Value)
		}

		if slices.ContainsFunc(runs, uses) {
			continue
		}

		e := c.exampleOf(command, "reads_"+rustname.Snake(name)+"_"+rustname.Snake(value.Value))
		c.give(&e, key, value.Value)

		c.report(value, fmt.Sprintf("value %s of the parameter %s%s", value.Value, name, ofTheCommand),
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

func (c *coverage) checkError(place field, declared controllers.DeclaredError) {
	refuses := func(o vectorcase.Case) bool { return !o.Succeeds() && declared.Matches(o.Stderr) }

	if slices.ContainsFunc(c.cases, refuses) {
		return
	}

	constructor := "CommandError::" + rustname.Snake(declared.Name)
	own := c.commandsWhere(func(entry cellmanifest.Command) bool { return entry.Preview == "" })
	why := "Only a run that ends with this error shows that a command refuses."

	at := slices.IndexFunc(own, func(command string) bool { return c.controllerHolds(command, constructor+"(") })
	if at == -1 {
		at = 0
		why += "\n    No controller names " + constructor + ", so no command refuses with this error yet."
	}

	e := c.exampleOf(own[at], "refuses_"+rustname.Snake(declared.Name))
	e.stdout = ""
	e.stderr = c.tool.Tool.Name + ": " + vectorcase.OpenPart("the action") + ": " +
		valueOfAMessage.ReplaceAllString(declared.Message, vectorcase.OpenPart("$1")) + "\n"

	c.report(place.key, "error "+declared.Name, why, e)
}

func (c *coverage) controllerHolds(command, text string) bool {
	controller, err := os.ReadFile(filepath.Join(c.controllers, rustname.Snake(command)+"_controller.rs"))

	return err == nil && strings.Contains(string(controller), text)
}

func (c *coverage) provesParameter(o vectorcase.Case, key configgen.Key) bool {
	if key.ConfigFile {
		_, held := c.filesBefore(o)[c.configFileOf(o)]

		return held
	}

	if c.tool.IsPlace(key.Name) {
		mark := "{" + key.Name + "}"

		for path := range c.filesAfter(o) {
			if path == key.Name || strings.HasPrefix(path, key.Name+"/") {
				return true
			}
		}

		typed := slices.ContainsFunc(o.Run, func(word string) bool { return strings.Contains(word, mark) })

		return !typed && strings.Contains(o.Stdout, mark)
	}

	value, given := c.valueIn(o, key)

	return given && (key.Required || parsed(value, key.Type) != parsed(defaultOf(key), key.Type))
}

func parsed(text string, kind configgen.Type) string {
	switch kind {
	case configgen.TypeInt:
		if number, err := strconv.ParseInt(text, 10, 64); err == nil {
			return strconv.FormatInt(number, 10)
		}
	case configgen.TypeBool:
		if value, err := strconv.ParseBool(strings.ToLower(text)); err == nil {
			return strconv.FormatBool(value)
		}
	case configgen.TypeDuration:
		if duration, err := time.ParseDuration(text); err == nil {
			return duration.String()
		}
	case configgen.TypeMap:
		return strings.Join(slices.Sorted(strings.SplitSeq(text, ",")), ",")
	}

	return text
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
		parts = append(parts, name+"="+scalarText(entries[name]))
	}

	return strings.Join(parts, ",")
}

func scalarText(held any) string {
	if number, isNumber := held.(float64); isNumber {
		return strconv.FormatFloat(number, 'f', -1, 64)
	}

	return fmt.Sprint(held)
}

func (c *coverage) filesBefore(o vectorcase.Case) map[string]string {
	files := map[string]string{}

	if o.After != "" {
		at := slices.IndexFunc(c.cases, func(earlier vectorcase.Case) bool { return earlier.Name == o.After })
		files = c.filesAfter(c.cases[at])
	}

	for _, file := range o.Files {
		files[file.Path] = file.Text
	}

	return files
}

func (c *coverage) filesAfter(o vectorcase.Case) map[string]string {
	files := c.filesBefore(o)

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
	if given := o.Given[key.Flag]; len(given) > 0 {
		return strings.Join(given, ","), true
	}

	var entries map[string]any
	if err := yaml.Unmarshal([]byte(c.filesBefore(o)[c.configFileOf(o)]), &entries); err != nil {
		return "", false
	}

	switch held := entries[key.Name].(type) {
	case nil:
		return "", false
	case []any:
		parts := make([]string, 0, len(held))
		for _, part := range held {
			parts = append(parts, scalarText(part))
		}

		return strings.Join(parts, ","), true
	case map[string]any:
		return textOf(held), true
	default:
		return scalarText(held), true
	}
}

func (c *coverage) configFileOf(o vectorcase.Case) string {
	at := slices.IndexFunc(c.tool.Keys, func(k configgen.Key) bool { return k.ConfigFile })
	if at == -1 {
		return ""
	}

	path := c.tool.Keys[at].Default
	if given := o.Given[c.tool.Keys[at].Flag]; len(given) > 0 {
		path = given[len(given)-1]
	}

	return pathOf(path)
}

func pathOf(text string) string {
	return strings.NewReplacer("{", "", "}", "").Replace(text)
}

func (c *coverage) fileOf(parameter string) vectorcase.File {
	key := c.key(parameter)
	entry := vectorcase.OpenPart("parameter") + ": " + vectorcase.OpenPart("value") + "\n"

	switch {
	case key.ConfigFile && key.Default == "":
		return vectorcase.File{Path: fileIn(c.firstDirectory()), Text: entry}
	case key.ConfigFile:
		return vectorcase.File{Path: pathOf(key.Default), Text: entry}
	case c.tool.IsDirectory(parameter):
		return vectorcase.File{Path: fileIn(parameter), Text: vectorcase.OpenPart("text of the file") + "\n"}
	default:
		return vectorcase.File{Path: parameter, Text: "#!/bin/sh\n" + vectorcase.OpenPart("the lines that answer like the program") + "\n"}
	}
}

func fileIn(directory string) string {
	return directory + "/" + vectorcase.OpenPart("name of a file")
}

func (c *coverage) firstDirectory() string {
	at := slices.IndexFunc(c.tool.Keys, func(k configgen.Key) bool { return c.tool.IsDirectory(k.Name) })
	if at == -1 {
		return vectorcase.OpenPart("a parameter with format: directory")
	}

	return c.tool.Keys[at].Name
}

func (c *coverage) exampleOf(command, does string) example {
	entry, _ := c.tool.Tool.Command(command)
	e := example{name: rustname.Snake(command) + "_" + does, words: []string{command}, stdout: vectorcase.OpenPart("the output of the command") + "\n"}

	for _, name := range entry.Parameters {
		key := c.key(name)

		switch {
		case !key.Required || c.tool.IsPlace(name):
		case key.ConfigFile:
			c.give(&e, key, c.exampleValue(key))
			e.files = append(e.files, c.fileOf(name))
		default:
			c.give(&e, key, c.exampleValue(key))
		}
	}

	if entry.Changes {
		e.words = append(e.words, "--force")
	}

	return e
}

func (c *coverage) give(e *example, key configgen.Key, value string) {
	entry, _ := c.tool.Tool.Command(e.words[0])

	at := slices.Index(entry.Arguments, key.Name)
	if at == -1 {
		flag := "--" + key.Flag + "="
		e.words = append(slices.DeleteFunc(e.words, func(word string) bool { return strings.HasPrefix(word, flag) }), flag+value)

		return
	}

	for len(e.arguments) <= at {
		e.arguments = append(e.arguments, c.exampleValue(c.key(entry.Arguments[len(e.arguments)])))
	}

	e.arguments[at] = value
}

func (c *coverage) exampleValue(key configgen.Key) string {
	switch {
	case key.ConfigFile:
		return fileIn("{" + c.firstDirectory() + "}")
	case c.tool.IsPlace(key.Name):
		return "{" + key.Name + "}"
	case key.Secret:
		return vectorcase.OpenPart(fmt.Sprintf("text with at least %d characters", key.Shortest))
	}

	switch key.Type {
	case configgen.TypeBool:
		return strconv.FormatBool(key.Default != "true")
	case configgen.TypeEnum:
		other := slices.IndexFunc(key.Values, func(value string) bool { return value != key.Default })

		return key.Values[max(other, 0)]
	case configgen.TypeMap:
		return vectorcase.OpenPart("name") + "=" + vectorcase.OpenPart("text")
	case configgen.TypeInt:
		return vectorcase.OpenPart("number")
	case configgen.TypeDuration:
		return vectorcase.OpenPart("duration")
	default:
		return vectorcase.OpenPart("text")
	}
}

func (e example) text() string {
	lines := []string{e.name + ":"}

	if e.after != "" {
		lines = append(lines, "  after: "+e.after)
	}

	if len(e.files) > 0 {
		lines = append(lines, "  files:")
	}

	for _, file := range e.files {
		lines = append(lines, "    "+file.Path+": "+configgen.Quote(file.Text))
	}

	words := make([]string, 0, len(e.words)+len(e.arguments))
	for _, word := range slices.Concat(e.words, e.arguments) {
		words = append(words, configgen.Quote(word))
	}

	lines = append(lines, "  run: ["+strings.Join(words, ", ")+"]", "  expect:")

	if e.stderr != "" {
		lines = append(lines, "    exit: 1", "    stderr: "+configgen.Quote(e.stderr))
	}

	if e.stdout != "" {
		lines = append(lines, "    stdout: "+configgen.Quote(e.stdout))
	}

	switch {
	case e.writes != "" && e.after != "":
		lines = append(lines, "    files:", "      "+fileIn(e.writes)+":")
	case e.writes != "":
		lines = append(lines,
			"    files:", "      "+fileIn(e.writes)+": "+configgen.Quote(vectorcase.OpenPart("text of the file")+"\n"),
			"    modes:", "      "+fileIn(e.writes)+": "+configgen.Quote(vectorcase.OpenPart("mode of the file, or remove modes when it is "+vectorcase.ModeOfANewFile)))
	}

	return strings.Join(lines, "\n") + "\n"
}

func checkCasesRunInTheSandbox(rootDir string, tests []entry) []Finding {
	if _, err := os.Stat(filepath.Join(rootDir, vectorcase.Path)); err != nil {
		return nil
	}

	for _, stage := range tests {
		command, _ := stage.Spec["command"].(string)
		held, _ := stage.Spec["args"].([]any)
		words := make([]string, 0, len(held))

		for _, word := range held {
			words = append(words, fmt.Sprint(word))
		}

		if vectorcase.IsStage(command, words) {
			return nil
		}
	}

	return []Finding{{
		Rule:    "forge-lint-cases-outside-of-the-sandbox",
		Path:    vectorcase.Path,
		Message: "no test stage of forge.yaml builds the cases and runs them in the documented sandbox, copy the stage from docs/usage.md of vectors-rust and change only the directory after --target-dir and before /debug",
	}}
}
