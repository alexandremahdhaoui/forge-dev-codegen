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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/enginealias"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

var valueOfAMessage = regexp.MustCompile(`\{([A-Za-z0-9]+)\}`)

const (
	engineOfTheCases = "e2e-test-runner"
	withForce        = "goes_on_with_force"
)

type casesSource struct {
	path string
	read func([]byte, commands.Declaration) ([]vectorcase.Case, error)
}

var generatedCases = casesSource{path: vectorcase.Path, read: vectorcase.Read}

type coverage struct {
	source   casesSource
	root     string
	tool     commands.Declaration
	cases    []vectorcase.Case
	kinds    portkinds.Table
	findings []Finding
}

type example struct {
	name      string
	after     string
	words     []string
	arguments []string
	files     []vectorcase.File
	stdin     string
	stdout    string
	stderr    string
	writes    string
}

func CheckCases(rootDir string) ([]Finding, error) {
	return checkCasesOf(rootDir, []casesSource{generatedCases})
}

func checkCasesOf(rootDir string, sources []casesSource) ([]Finding, error) {
	findings := []Finding{}

	for _, place := range []string{goldenpath.CommandsOfRust, goldenpath.CommandsOfGo} {
		if _, err := os.Stat(filepath.Join(rootDir, place)); errors.Is(err, fs.ErrNotExist) {
			continue
		}

		tool, declared, err := commands.ReadCell(rootDir, place)
		if err != nil {
			return nil, err
		}

		if !declared {
			continue
		}

		c := coverage{source: sources[0], root: rootDir, tool: tool}

		for _, source := range sources {
			cases, err := source.casesOf(rootDir, tool)
			if err != nil {
				return nil, err
			}

			c.cases = append(c.cases, vectorcase.RunsOf(cases)...)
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

func (s casesSource) casesOf(rootDir string, tool commands.Declaration) ([]vectorcase.Case, error) {
	doc, err := os.ReadFile(filepath.Join(rootDir, s.path))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("reading the cases: %w", err)
	}

	cases, err := s.read(doc, tool)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", s.path, err)
	}

	return cases, nil
}

func (c *coverage) check() error {
	source, err := os.ReadFile(filepath.Join(c.root, controllers.File))
	if err != nil {
		return fmt.Errorf("reading the places in %s: %w", controllers.File, err)
	}

	commands, err := sectionsOf(c.tool.Path, c.tool.Source)
	if err != nil {
		return err
	}

	program, err := sectionsOf(controllers.File, source)
	if err != nil {
		return err
	}

	for _, declared := range []field{commands["parameters"], program["settings"]} {
		for _, parameter := range declared.fields().inOrder() {
			c.checkParameter(parameter)
		}
	}

	for _, command := range commands["commands"].fields().inOrder() {
		c.checkCommand(command)
	}

	for _, controller := range program["controllers"].fields().inOrder() {
		if err := c.checkPorts(controller); err != nil {
			return err
		}
	}

	messages := program["errors"].fields()

	for _, declared := range c.tool.Program.Errors {
		c.checkError(messages[declared.Name], declared)
	}

	if err := c.checkServers(); err != nil {
		return err
	}

	slices.SortStableFunc(c.findings, func(a, b Finding) int { return comparePlaces(a.Path, b.Path) })

	return nil
}

func sectionsOf(path string, source []byte) (fields, error) {
	root, err := yaml12.Read(source)
	if err != nil {
		return nil, fmt.Errorf("reading the places in %s: %w", path, err)
	}

	if len(root.Content) == 0 {
		return fields{}, nil
	}

	return field{path: path, value: root.Content[0]}.fields(), nil
}

func comparePlaces(a, b string) int {
	if files := strings.Compare(a[:strings.Index(a, ":")], b[:strings.Index(b, ":")]); files != 0 {
		return files
	}

	var lineA, lineB, columnA, columnB int

	_, _ = fmt.Sscanf(a[strings.Index(a, ":"):], ":%d:%d", &lineA, &columnA)
	_, _ = fmt.Sscanf(b[strings.Index(b, ":"):], ":%d:%d", &lineB, &columnB)

	if lineA != lineB {
		return lineA - lineB
	}

	return columnA - columnB
}

type field struct {
	path  string
	key   *document.Node
	value *document.Node
}

type fields map[string]field

func (f field) fields() fields {
	found := fields{}

	if f.value == nil || f.value.Kind != document.MappingNode {
		return found
	}

	for i := 0; i < len(f.value.Content); i += 2 {
		found[f.value.Content[i].Value] = field{path: f.path, key: f.value.Content[i], value: f.value.Content[i+1]}
	}

	return found
}

func (f fields) inOrder() []field {
	return slices.SortedFunc(maps.Values(f), func(a, b field) int { return a.key.Line - b.key.Line })
}

func (c *coverage) report(path string, at *document.Node, what, why string, e example) {
	c.missing(path, at, what, why+"\n"+c.serverOf(e.words[0]), e.text())
}

func (c *coverage) missing(path string, at *document.Node, what, why, text string) {
	c.findings = append(c.findings, Finding{
		Rule: "forge-lint-case-missing",
		Path: fmt.Sprintf("%s:%d:%d", path, at.Line, at.Column),
		Message: fmt.Sprintf("no case proves the %s\n    %s    Add this case to %s and replace every %s:\n\n%s",
			what, why, c.source.path, vectorcase.OpenPart("..."), text),
	})
}

func (c *coverage) serverOf(command string) string {
	entry, _ := c.tool.Tool.Command(command)

	ports := c.tool.ControllerOf(entry).Ports
	if len(ports) == 0 {
		return ""
	}

	text := fmt.Sprintf("    The command %s also reads %s of the server, and the wiring adds these flags to the command:\n", command, strings.Join(ports, " and "))

	for _, key := range c.tool.AddedByTheWiring(entry) {
		text += "      --" + key.Flag + ": " + key.Doc + "\n"
	}

	return text + "    A flag that names a file takes a file of the case, such as {homeDir}/server.db, and !!binary holds its bytes in base64.\n"
}

func (c *coverage) proving(command string) []vectorcase.Case {
	return slices.DeleteFunc(c.runsOf(command), func(o vectorcase.Case) bool { return !o.Succeeds() })
}

func (c *coverage) runsOf(command string) []vectorcase.Case {
	return slices.DeleteFunc(slices.Clone(c.cases), func(o vectorcase.Case) bool {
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

func (c *coverage) checkCommand(command field) {
	name := command.key.Value

	if len(c.successful(name)) == 0 {
		c.report(command.path, command.key, "command "+name,
			"Only a successful run of the real program shows that the command works.",
			c.exampleOf(name, "runs"))
	}

	if entry, _ := c.tool.Tool.Command(name); entry.Formatting != nil {
		formats := command.fields()["formatting"].fields()["formats"]
		c.checkValues(formats, commands.KeyOfTheFormat(*entry.Formatting), name, " of the command "+name, c.successful(name))
	}
}

func (c *coverage) checkPorts(controller field) error {
	name := controller.key.Value

	changing := c.commandsWhere(func(entry cellmanifest.Command) bool { return entry.Changes && c.tool.ControllerOf(entry).Name == name })
	ports := controller.fields()["ports"].value

	if len(changing) == 0 || ports == nil {
		return nil
	}

	for _, node := range ports.Content {
		if node.Kind != document.MappingNode {
			continue
		}

		var port struct {
			Kind string         `yaml:"kind"`
			Spec map[string]any `yaml:"spec"`
		}
		if err := node.Decode(&port); err != nil {
			return fmt.Errorf("reading a port of the controller %s: %w", name, err)
		}

		settings := map[string]string{}

		for key, value := range port.Spec {
			if parameter, isText := value.(string); isText {
				settings[key] = parameter
			}
		}

		c.checkChange(controller.path, node, changing, portkinds.CommandPort{Kind: port.Kind, Settings: settings})
	}

	return nil
}

func (c *coverage) checkChange(path string, at *document.Node, changing []string, port portkinds.CommandPort) {
	words := c.kinds.ShownWords(port)
	if len(words) == 0 {
		return
	}

	shows := func(o vectorcase.Case) bool {
		return slices.ContainsFunc(words, func(text string) bool { return strings.Contains("\n"+o.Stdout, "\n"+text) })
	}

	if slices.ContainsFunc(changing, func(command string) bool { return slices.ContainsFunc(c.successful(command), shows) }) {
		return
	}

	e := c.exampleOf(changing[0], "performs_"+rustname.Snake(port.Kind))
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

	c.report(path, at, fmt.Sprintf("change %s in %s of the command %s", port.Kind, strings.Join(settings, " and "), strings.Join(changing, " or ")),
		"Only a successful run that lists the change shows that the program performs it and changes nothing else.", e)
}

func (c *coverage) checkParameter(parameter field) {
	name := parameter.key.Value

	if name == controllers.Force {
		c.checkForce(parameter)

		return
	}

	listing := c.commandsWhere(func(entry cellmanifest.Command) bool {
		return slices.Contains(entry.Input, name) || entry.Preview == "" && slices.Contains(c.tool.SettingsOf(entry), name)
	})

	for _, command := range listing {
		c.checkUse(parameter, command, " of the command "+command, c.proving(command))
	}

	reading := c.commandsWhere(func(entry cellmanifest.Command) bool {
		return c.key(name).ConfigFile || slices.Contains(entry.Parameters, name)
	})

	if len(listing) == 0 && len(reading) > 0 {
		c.checkUse(parameter, reading[0], "", c.successful(""))
	}
}

func (c *coverage) checkForce(parameter field) {
	forced := func(o vectorcase.Case) bool { return len(o.Given[controllers.Force]) > 0 }

	for _, command := range c.commandsWhere(func(entry cellmanifest.Command) bool { return entry.Force != "" && entry.Preview == "" }) {
		if slices.ContainsFunc(c.runsOf(command), forced) {
			continue
		}

		c.report(parameter.path, parameter.key, "parameter "+controllers.Force+" of the command "+command,
			"Only a run with --force shows what the command does with this flag.", c.exampleOf(command, withForce))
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
		c.checkValues(parameter.fields()["enum"], key, command, ofTheCommand, runs)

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

	c.report(parameter.path, parameter.key, "parameter "+name+ofTheCommand, whyOf(c.tool.IsPlace(name), key), e)
}

func (c *coverage) checkValues(values field, key configgen.Key, command, ofTheCommand string, runs []vectorcase.Case) {
	name := key.Name

	for _, value := range values.value.Content {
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

		c.report(values.path, value, fmt.Sprintf("value %s of the parameter %s%s", value.Value, name, ofTheCommand),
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

	constructor := "ControllerError::" + rustname.Snake(declared.Name)
	if c.isGo() {
		constructor = "New" + goname.Exported(declared.Name)
	}

	own := c.commandsWhere(func(entry cellmanifest.Command) bool { return entry.Preview == "" })
	why := "Only a run that ends with this error shows that a command refuses."

	at := slices.IndexFunc(own, func(command string) bool {
		entry, _ := c.tool.Tool.Command(command)

		return c.controllerHolds(c.tool.ControllerOf(entry), constructor+"(")
	})
	if at == -1 {
		if slices.ContainsFunc(c.tool.Program.Controllers, func(o controllers.Controller) bool { return c.controllerHolds(o, constructor+"(") }) {
			return
		}

		at = 0
		why += "\n    No controller names " + constructor + ", so no command refuses with this error yet."
	}

	e := c.exampleOf(own[at], "refuses_"+rustname.Snake(declared.Name))
	e.stdout = ""
	e.stderr = c.tool.Tool.Name + ": " + vectorcase.OpenPart("the action") + ": " +
		valueOfAMessage.ReplaceAllString(declared.Message, vectorcase.OpenPart("$1")) + "\n"

	c.report(place.path, place.key, "error "+declared.Name, why, e)
}

func (c *coverage) controllerHolds(controller controllers.Controller, text string) bool {
	files := []string{filepath.Join(c.root, goldenpath.ControllerDirectory, controller.Snake+"_controller.rs")}
	if c.isGo() {
		files, _ = filepath.Glob(filepath.Join(c.root, "internal", "controller", goname.Word(controller.Name)+"controller", "*.go"))
	}

	return slices.ContainsFunc(files, func(file string) bool {
		source, err := os.ReadFile(file)

		return err == nil && strings.Contains(string(source), text)
	})
}

func (c *coverage) isGo() bool {
	return strings.HasPrefix(c.tool.Path, goldenpath.CommandsOfGo+"/")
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
	if err := yaml12.Decode([]byte(c.filesBefore(o)[c.configFileOf(o)]), &entries); err != nil {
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

	if slices.ContainsFunc(slices.Concat(entry.Parameters, entry.Arguments), c.isAFile) {
		e.stdin = vectorcase.OpenPart("content of the file") + "\n"
	}

	if entry.Changes || does == withForce {
		e.words = append(e.words, "--"+controllers.Force)
	}

	return e
}

func (c *coverage) isAFile(name string) bool {
	return c.tool.Tool.Parameters[name]["format"] == cellmanifest.FormatFile
}

func (c *coverage) giveInTheConfigFile(e *example, list configgen.Key) {
	at := slices.IndexFunc(c.tool.Keys, func(k configgen.Key) bool { return k.ConfigFile })
	key := c.tool.Keys[at]
	file := c.fileOf(key.Name)

	fields := make([]string, 0, len(list.Fields))
	for _, field := range list.Fields {
		fields = append(fields, field+": "+vectorcase.OpenPart("text"))
	}

	file.Text = list.Name + ":\n  - " + strings.Join(fields, "\n    ") + "\n"
	e.files = append(e.files, file)

	if key.Default == "" {
		c.give(e, key, c.exampleValue(key))
	}
}

func (c *coverage) give(e *example, key configgen.Key, value string) {
	if key.HoldsRecords() {
		c.giveInTheConfigFile(e, key)

		return
	}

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
	case c.isAFile(key.Name):
		return "-"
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

	lines = append(lines, "  run:")
	for _, word := range slices.Concat(strings.Fields(e.words[0]), e.words[1:], e.arguments) {
		lines = append(lines, "    - "+configgen.Quote(word))
	}

	if e.stdin != "" {
		lines = append(lines, "  stdin: "+configgen.Quote(e.stdin))
	}

	lines = append(lines, "  expect:")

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

func casesOfTheRunner(cfg forgeConfig) ([]casesSource, error) {
	sources := []casesSource{}

	for _, stage := range cfg.Test {
		written, _ := stage.Spec["cases"].(string)
		path := filepath.Clean(written)

		if !enginealias.Runs(engineOfTheCases, stage.Runner, cfg.Engines) || filepath.Dir(filepath.Dir(path)) != "." {
			continue
		}

		defaults, err := defaultsOfAStage(stage)
		if err != nil {
			return nil, err
		}

		sources = append(sources, casesSource{path: path, read: defaults.Read})
	}

	return sources, nil
}

func defaultsOfAStage(stage entry) (vectorcase.Defaults, error) {
	raw, err := yaml.Marshal(stage.Spec["expect"])
	if err != nil {
		return vectorcase.Defaults{}, fmt.Errorf("reading expect of the stage %s: %w", stage.Name, err)
	}

	var expect struct {
		Default vectorcase.Defaults `json:"default"`
	}
	if err := yaml12.Decode(raw, &expect); err != nil {
		return vectorcase.Defaults{}, fmt.Errorf("reading expect of the stage %s: %w", stage.Name, err)
	}

	if err := expect.Default.Check(); err != nil {
		return vectorcase.Defaults{}, fmt.Errorf("reading expect.default of the stage %s: %w", stage.Name, err)
	}

	return expect.Default, nil
}

func playsTheGeneratedCases(sources []casesSource) bool {
	return slices.ContainsFunc(sources, func(source casesSource) bool { return source.path == generatedCases.path })
}

func isThere(rootDir string, source casesSource) bool {
	_, err := os.Stat(filepath.Join(rootDir, source.path))

	return err == nil
}

func checkCasesRunInTheSandbox(rootDir string, tests []entry) []Finding {
	if !isThere(rootDir, generatedCases) {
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
		Message: "no test stage of forge.yaml runs the cases in a sandbox, copy the stage from docs/usage.md of e2e-test-runner. A stage with the generated program is right too, copy it from docs/usage.md of vectors-rust and change only the directory after --target-dir and before /debug",
	}}
}
