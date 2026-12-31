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
	"embed"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/documenttypes"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

//go:embed runtime/rust/*.rs runtime/go/*.tmpl
var runtimeFiles embed.FS

const (
	UndoKeep       = "keep"
	UndoRestore    = "restore"
	UndoImpossible = "impossible"
)

const (
	systemBody           = "system"
	crateOfEveryFunction = "thiserror"
)

type CommandCell struct {
	Tool       string
	Parameters []Parameter
	Commands   []Command
}

type Parameter struct {
	Name   string
	Type   string
	Format string
	Enum   bool
}

type Command struct {
	Name  string
	Ports []CommandPort
}

type CommandPort struct {
	Kind     string            `json:"kind"`
	Settings map[string]string `json:"spec"`
}

type CommandUse struct {
	Reads         bool
	TakesRequests bool
	Changes       bool
	Settings      []string
	Schemas       []string
}

type Crate struct {
	Name     string
	Version  string
	Git      string
	Rev      string
	Features []string
	Optional bool
}

type CommandPorts struct {
	tool      string
	kinds     []Kind
	commands  []commandPorts
	language  string
	withSteps bool
	openAPI   string
	types     []documenttypes.Type
}

type commandPorts struct {
	name      string
	functions []portFunction
}

type portFunction struct {
	name       string
	kind       Kind
	parameters map[string]string
}

type FunctionCase struct {
	Name  string         `json:"name"`
	Calls []FunctionCall `json:"calls"`
}

type FunctionCall struct {
	Given   []string               `json:"given"`
	Takes   map[string]interface{} `json:"takes"`
	Force   *bool                  `json:"force"`
	Answers *string                `json:"answers"`
	Shows   []string               `json:"shows"`
	Refuses string                 `json:"refuses"`
	Then    []Check                `json:"then"`
}

type Check struct {
	Run    string  `json:"run"`
	Prints *string `json:"prints"`
}

var (
	toolName    = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	settingName = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
)

func undoValues() []string { return []string{UndoKeep, UndoRestore, UndoImpossible} }

func runtimeHelpers(language string) []string {
	if language == Go {
		return []string{"cron", "documents", "endings", "files", "git", "git_commits", "git_signatures", "listing", "programs", "reasons"}
	}

	files, _ := fs.Glob(runtimeFiles, path.Join("runtime", language, "adapter_run_*"))
	names := []string{}

	for _, file := range files {
		name := strings.TrimPrefix(strings.TrimSuffix(path.Base(file), path.Ext(file)), "adapter_")
		if name != "run_journal" && name != "run_system" {
			names = append(names, name)
		}
	}

	return names
}

func (k Kind) IsFunction() bool { return k.Function != "" }

func (k Kind) checksSignatures() bool { return k.Answers == "fetched" || k.Answers == "verified" }

func (k Kind) ReplacesEditedFiles() bool {
	return slices.ContainsFunc(k.Shows, func(words string) bool { return strings.Contains(words, " edited ") })
}

func (k Kind) bodies() []string {
	if k.IsFunction() {
		return []string{systemBody}
	}

	return sortedKeys(k.Adapters)
}

func (k Kind) checkFunction() error {
	if k.Fails || len(k.Methods) > 0 || len(k.Adapters) > 0 {
		return fmt.Errorf("it names a function, and fails, methods and adapters belong to a kind of a server")
	}

	if k.Undo != "" && !slices.Contains(undoValues(), k.Undo) {
		return fmt.Errorf("its undo is %q, undo is one of %s, a kind without the key only reads", k.Undo, list(undoValues()))
	}

	if len(k.Settings) == 0 {
		return fmt.Errorf("its spec holds no setting, a function reaches the outside through a directory or a program")
	}

	names := map[string]string{}

	for _, name := range sortedKeys(k.Settings) {
		if err := checkFunctionSetting(name, k.Settings[name]); err != nil {
			return fmt.Errorf("setting %q: %w", name, err)
		}

		names[name] = name
	}

	function, err := expand(k.Function, names)
	if err != nil {
		return fmt.Errorf("function: %w", err)
	}

	if function == k.Function || !rustname.IsSnakeIdent(function) {
		return fmt.Errorf("its function is %q, a function is lowercase letters, digits and underscores with at least one setting in braces", k.Function)
	}

	if k.Undo != "" && len(k.Shows) == 0 {
		return fmt.Errorf("it changes something and has no shows, shows holds the words that a command prints for this change")
	}

	if k.Undo == "" && k.Shows != nil {
		return fmt.Errorf("it only reads, and shows belongs to a kind that changes something")
	}

	for _, words := range k.Shows {
		if _, err := expand(words, names); err != nil {
			return fmt.Errorf("shows: %w", err)
		}
	}

	return k.checkFunctionTypes()
}

func (k Kind) checkShownWords() error {
	places := map[string]string{}
	for name := range k.Settings {
		places[name] = "SANDBOX/" + name
	}

	seen := map[string]bool{}

	for _, c := range k.functionCases {
		for _, call := range c.Calls {
			recognized := len(call.Shows) == 0

			for _, words := range k.Shows {
				wanted, err := expand(words, places)
				if err != nil {
					return fmt.Errorf("shows: %w", err)
				}

				if slices.ContainsFunc(call.Shows, func(line string) bool { return strings.HasPrefix(line, wanted) }) {
					recognized = true
					seen[words] = true
				}
			}

			if !recognized {
				return fmt.Errorf("case %q shows a change without the words %s of %s", c.Name, list(k.Shows), kindFile)
			}
		}
	}

	for _, words := range k.Shows {
		if !seen[words] {
			return fmt.Errorf("no case shows %q, which shows of %s promises", words, kindFile)
		}
	}

	return nil
}

func (t Table) ShownWords(port CommandPort) []string {
	return t.kinds[port.Kind].shownWords(port.Settings)
}

func (k Kind) shownWords(settings map[string]string) []string {
	parameters := map[string]string{}
	for setting, parameter := range settings {
		parameters[setting] = "{" + parameter + "}"
	}

	words := []string{}

	for _, pattern := range k.Shows {
		text, err := expand(pattern, parameters)
		if err != nil {
			continue
		}

		words = append(words, text)
	}

	return words
}

func checkFunctionSetting(name string, setting Setting) error {
	if setting.OneProperty != "" || setting.EveryProperty != "" {
		return fmt.Errorf("oneProperty and everyProperty belong to a kind of a server")
	}

	if !settingName.MatchString(name) || !rustname.IsModuleName(rustname.Snake(name)) || name == "request" {
		return fmt.Errorf("a name is camel case such as signersDirectory and no word of Rust, and request is taken")
	}

	if types := append(cellmanifest.PathFormats(), settingOfASchema); !slices.Contains(types, setting.Type) {
		return fmt.Errorf("its type is %q, a type is one of %s", setting.Type, list(types))
	}

	return nil
}

func (k Kind) checkFunctionTypes() error {
	seen := map[string]bool{}

	for i, argument := range k.Takes {
		if !rustname.IsModuleName(argument.Name) || seen[argument.Name] {
			return fmt.Errorf("argument %d: its name is %q, each name is lowercase letters, digits and underscores and occurs once", i, argument.Name)
		}

		seen[argument.Name] = true

		if _, known := rustTypes[argument.Type]; !known || argument.Type == typedDocuments {
			return fmt.Errorf("argument %s: its type is %q, a type is one of %s", argument.Name, argument.Type, list(sortedKeys(rustTypes)))
		}
	}

	if k.Undo != "" {
		if k.Answers != "" || len(k.Takes) == 0 {
			return fmt.Errorf("it changes something, so it takes at least one argument and answers nothing")
		}

		return nil
	}

	if _, known := rustTypes[k.Answers]; !known {
		return fmt.Errorf("it only reads and answers %q, an answer is one of %s", k.Answers, list(sortedKeys(rustTypes)))
	}

	return k.checkTypedDocuments()
}

func (k Kind) checkFunctionCases() error {
	names := map[string]bool{}

	if len(k.functionCases) == 0 {
		return fmt.Errorf("it holds no case")
	}

	for i, c := range k.functionCases {
		if c.Name == "" || names[c.Name] {
			return fmt.Errorf("case %d carries the name %q, each case has its own name", i, c.Name)
		}

		names[c.Name] = true

		if len(c.Calls) == 0 {
			return fmt.Errorf("case %q: it calls nothing", c.Name)
		}

		for j, call := range c.Calls {
			if err := k.checkFunctionCall(call); err != nil {
				return fmt.Errorf("case %q: call %d: %w", c.Name, j, err)
			}
		}
	}

	return k.checkShownWords()
}

func (k Kind) checkFunctionCall(call FunctionCall) error {
	required, allowed := []string{}, []string{}

	for _, argument := range k.Takes {
		allowed = append(allowed, argument.Name)

		if !rustTypes[argument.Type].Optional {
			required = append(required, argument.Name)
		}
	}

	for _, name := range sortedKeys(call.Takes) {
		if !slices.Contains(allowed, name) {
			return fmt.Errorf("it passes %s, the kind takes %s", name, list(allowed))
		}
	}

	for _, name := range required {
		if _, passed := call.Takes[name]; !passed {
			return fmt.Errorf("it leaves out %s, the kind takes %s", name, list(allowed))
		}
	}

	expected, holds, other := "answers", call.Answers != nil, call.Shows != nil
	if k.Undo != "" {
		expected, holds, other = "shows", other, holds
	}

	if other || holds == (call.Refuses != "") {
		return fmt.Errorf("it names %s or refuses, exactly one of them", expected)
	}

	for _, check := range call.Then {
		if check.Run == "" || check.Prints == nil {
			return fmt.Errorf("an entry of then names run and prints, both of them")
		}
	}

	return nil
}

func (l language) checkFunctionKeys(k Kind, name string) error {
	if !k.IsFunction() {
		if len(l.Helpers) > 0 || len(l.States) > 0 {
			return fmt.Errorf("%s: helpers and states belong to a kind with a function", languageFile)
		}

		return nil
	}

	for _, helper := range l.Helpers {
		if !slices.Contains(runtimeHelpers(name), helper) {
			return fmt.Errorf("%s names the helper %q, the helpers are %s", languageFile, helper, list(runtimeHelpers(name)))
		}
	}

	if len(l.States) > 0 && k.Undo != UndoRestore {
		return fmt.Errorf("%s names states, only a kind with undo %s has them", languageFile, UndoRestore)
	}

	if name == Go {
		return checkGoTypes(k)
	}

	for _, needed := range l.Crates[systemBody] {
		if _, known := rustCrates[needed]; !known {
			return fmt.Errorf("%s needs the crate %q, the known crates are %s", languageFile, needed, list(sortedKeys(rustCrates)))
		}
	}

	return nil
}

func (t Table) Functions() Table {
	return t.where(Kind.IsFunction)
}

func (t Table) WrittenIn(language string) Table {
	return t.where(func(kind Kind) bool {
		_, written := kind.languages[language]

		return written
	})
}

func (t Table) ofServers() Table {
	return t.where(func(kind Kind) bool { return !kind.IsFunction() })
}

func (t Table) ResolveCommands(language string, cell CommandCell) (CommandPorts, error) {
	if !toolName.MatchString(cell.Tool) {
		return CommandPorts{}, fmt.Errorf("the tool is named %q, a name is lowercase letters, digits and dashes", cell.Tool)
	}

	resolved := CommandPorts{tool: cell.Tool, language: language}
	used := map[string]Kind{}
	modules := map[string]string{}

	for _, command := range cell.Commands {
		module := rustname.Snake(command.Name)
		if !rustname.IsSnakeIdent(module) {
			return CommandPorts{}, fmt.Errorf("the command %q has no name that Rust can spell", command.Name)
		}

		if other, taken := modules[module]; taken {
			return CommandPorts{}, fmt.Errorf("the commands %q and %q lead to one name %s", other, command.Name, module)
		}

		modules[module] = command.Name

		ports, err := t.resolveCommand(language, command, cell.Parameters)
		if err != nil {
			return CommandPorts{}, fmt.Errorf("command %q: %w", command.Name, err)
		}

		for _, function := range ports.functions {
			used[function.kind.Kind] = function.kind
		}

		resolved.commands = append(resolved.commands, ports)
	}

	for _, name := range sortedKeys(used) {
		resolved.kinds = append(resolved.kinds, used[name])
	}

	return resolved, nil
}

func (t Table) UseOf(language string, ports []CommandPort, parameters []Parameter) (CommandUse, error) {
	resolved, err := t.resolveCommand(language, Command{Ports: ports}, parameters)
	if err != nil {
		return CommandUse{}, err
	}

	return resolved.use(), nil
}

func (t Table) resolveCommand(language string, command Command, parameters []Parameter) (commandPorts, error) {
	resolved := commandPorts{name: command.Name}
	entries := map[string]string{}

	for i, port := range command.Ports {
		function, err := t.resolveFunction(language, port, parameters)
		if err != nil {
			return commandPorts{}, fmt.Errorf("port %d: %w", i, err)
		}

		if other, taken := entries[function.name]; taken {
			return commandPorts{}, fmt.Errorf("two ports lead to the function %s, first %s and then %s, a command names each function once", function.name, other, function.describe())
		}

		if err := refuseSharedWords(resolved.functions, function); err != nil {
			return commandPorts{}, err
		}

		entries[function.name] = function.describe()
		resolved.functions = append(resolved.functions, function)
	}

	return resolved, nil
}

func refuseSharedWords(earlier []portFunction, function portFunction) error {
	for _, other := range earlier {
		for _, first := range other.shownWords() {
			for _, second := range function.shownWords() {
				if strings.HasPrefix(first, second) || strings.HasPrefix(second, first) {
					return fmt.Errorf("%s shows %q and %s shows %q, so nobody can tell the two changes apart", other.describe(), first, function.describe(), second)
				}
			}
		}
	}

	return nil
}

func (f portFunction) shownWords() []string {
	return f.kind.shownWords(f.parameters)
}

func (f portFunction) describe() string {
	settings := []string{}
	for _, setting := range sortedKeys(f.parameters) {
		settings = append(settings, setting+" "+f.parameters[setting])
	}

	return f.kind.Kind + " with " + strings.Join(settings, " and ")
}

func (t Table) resolveFunction(language string, port CommandPort, parameters []Parameter) (portFunction, error) {
	functions := t.Functions().WrittenIn(language)

	kind, known := t.Functions().Kind(port.Kind)
	if _, ofServer := t.ofServers().Kind(port.Kind); ofServer {
		return portFunction{}, fmt.Errorf("the kind %q belongs to a server, the kinds of a command are %s", port.Kind, list(functions.Names()))
	}

	if !known {
		return portFunction{}, fmt.Errorf("the kind is %q, the kinds of a command are %s", port.Kind, list(functions.Names()))
	}

	if _, written := kind.languages[language]; !written {
		return portFunction{}, fmt.Errorf("the kind %s has no %s body, the languages are %s", port.Kind, language, list(sortedKeys(kind.languages)))
	}

	for _, setting := range sortedKeys(port.Settings) {
		if _, declared := kind.Settings[setting]; !declared {
			return portFunction{}, fmt.Errorf("%s holds the setting %q in its spec, its settings are %s", port.Kind, setting, list(sortedKeys(kind.Settings)))
		}
	}

	names := map[string]string{}

	for _, setting := range sortedKeys(kind.Settings) {
		var err error

		if format := kind.Settings[setting].Type; format == settingOfASchema {
			err = checkSchemaName(port, setting)
		} else {
			err = checkParameter(port, setting, format, parameters)
		}

		if err != nil {
			return portFunction{}, err
		}

		names[setting] = rustname.Snake(port.Settings[setting])
	}

	name, err := expand(kind.Function, names)
	if err != nil {
		return portFunction{}, fmt.Errorf("naming the function of %s: %w", port.Kind, err)
	}

	return portFunction{name: name, kind: kind, parameters: port.Settings}, nil
}

func checkParameter(port CommandPort, setting, format string, parameters []Parameter) error {
	named, given := port.Settings[setting]
	if !given {
		return fmt.Errorf("%s names no %s in its spec, %s is a parameter with format: %s", port.Kind, setting, setting, format)
	}

	index := slices.IndexFunc(parameters, func(p Parameter) bool { return p.Name == named })
	if index < 0 {
		names := []string{}
		for _, parameter := range parameters {
			names = append(names, parameter.Name)
		}

		return fmt.Errorf("%s names %q as its %s, which is no parameter of the tool, the parameters are %s", port.Kind, named, setting, list(names))
	}

	if parameters[index].Format != format {
		return fmt.Errorf("%s names %q as its %s, and that parameter has the format %q, write format: %s", port.Kind, named, setting, parameters[index].Format, format)
	}

	return nil
}

func (c CommandPorts) Changes() bool {
	return slices.ContainsFunc(c.kinds, func(kind Kind) bool { return kind.Undo != "" })
}

func (c CommandPorts) KeepsRecord() bool {
	return slices.ContainsFunc(c.kinds, func(kind Kind) bool { return kind.Undo == UndoKeep || kind.Undo == UndoRestore })
}

func (c CommandPorts) Command(name string) CommandUse {
	for _, command := range c.commands {
		if command.name == name {
			return command.use()
		}
	}

	return CommandUse{Settings: []string{}}
}

func (c commandPorts) use() CommandUse {
	use := CommandUse{Settings: c.settings()}

	for _, function := range c.functions {
		use.Reads = use.Reads || function.kind.Undo == ""
		use.TakesRequests = use.TakesRequests || function.kind.Undo == "" && len(function.kind.Takes) > 0
		use.Changes = use.Changes || function.kind.Undo != ""

		if schema := function.schema(); schema != "" {
			use.Schemas = append(use.Schemas, schema)
		}
	}

	return use
}

func (c commandPorts) settings() []string {
	fields := map[string]bool{}

	for _, function := range c.functions {
		for setting, parameter := range function.parameters {
			if function.kind.Settings[setting].Type != settingOfASchema {
				fields[rustname.Snake(parameter)] = true
			}
		}
	}

	return sortedKeys(fields)
}

func (l language) crates() []string {
	return append([]string{crateOfEveryFunction}, l.Crates[systemBody]...)
}

func (c CommandPorts) Crates() []Crate {
	needed := map[string]bool{}

	for _, kind := range c.kinds {
		for _, name := range kind.languages[c.language].crates() {
			needed[name] = true
		}
	}

	crates := make([]Crate, 0, len(needed))
	for _, name := range sortedKeys(needed) {
		crates = append(crates, rustCrates[name])
	}

	return crates
}

func (c Crate) Line() string {
	keys := []string{fmt.Sprintf("version = %q", c.Version)}
	if c.Git != "" {
		keys = []string{fmt.Sprintf("git = %q", c.Git), fmt.Sprintf("rev = %q", c.Rev)}
	}

	if len(c.Features) > 0 {
		keys = append(keys, "features = ["+rustStrings(c.Features)+"]")
	}

	if c.Optional {
		keys = append(keys, "optional = true")
	}

	if len(keys) == 1 {
		return fmt.Sprintf("%s = %q", c.Name, c.Version)
	}

	return c.Name + " = { " + strings.Join(keys, ", ") + " }"
}

func (c CommandPorts) CheckCrates(cellDir string) error {
	crates := c.Crates()
	if len(crates) == 0 {
		return nil
	}

	manifest, declared, err := cratesAbove(cellDir)
	if err != nil {
		return fmt.Errorf("checking the crates of the port kinds: %w", err)
	}

	for _, needed := range crates {
		if declaration, found := declared[needed.Name]; found {
			if err := checkExactNumbers("the port kinds "+list(c.kindsThatNeed(needed.Name)), manifest, needed.Name, declaration); err != nil {
				return err
			}

			continue
		}

		remedy := needed.Line()
		if needed.Optional {
			remedy += fmt.Sprintf(", and list %q under the feature %s", "dep:"+needed.Name, rustlayers.Name(rustlayers.Adapter))
		}

		return fmt.Errorf("the port kinds %s need the crate %s, add this line to %s under [dependencies]: %s", list(c.kindsThatNeed(needed.Name)), needed.Name, manifest, remedy)
	}

	return nil
}

func (c CommandPorts) kindsThatNeed(crate string) []string {
	names := []string{}

	for _, kind := range c.kinds {
		if slices.Contains(kind.languages[c.language].crates(), crate) {
			names = append(names, kind.Kind)
		}
	}

	return names
}

func parseRuntime(language string) *template.Template {
	return template.Must(template.New(language).Option("missingkey=error").Funcs(runtimeFunctions).ParseFS(runtimeFiles, path.Join("runtime", language, "*")))
}
