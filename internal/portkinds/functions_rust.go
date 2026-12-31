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
	"bytes"
	"fmt"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/documenttypes"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	AddressesOfGit = "addresses"
	unsignedCommit = "UnsignedCommit"
)

type rustType struct {
	Spelled  string
	Declares string
	Optional bool
}

var rustTypes = map[string]rustType{
	"boolean":        {Spelled: "bool"},
	"builtCommit":    {Spelled: "BuiltCommit", Declares: "BuiltCommit"},
	"bytes":          {Spelled: "Vec<u8>"},
	"commitContent":  {Spelled: "CommitContent", Declares: "CommitContent"},
	"fetched":        {Spelled: "Fetched", Declares: "Fetched"},
	"mode":           {Spelled: "u32"},
	"optionalFile":   {Spelled: "Option<FileContent>", Declares: "FileContent", Optional: true},
	"optionalFiles":  {Spelled: "Option<Vec<NamedFile>>", Declares: "NamedFile", Optional: true},
	"optionalString": {Spelled: "Option<String>", Optional: true},
	"programOutput":  {Spelled: "ProgramOutput", Declares: "ProgramOutput"},
	"seconds":        {Spelled: "i64"},
	"string":         {Spelled: "String"},
	"stringList":     {Spelled: "Vec<String>"},
	typedDocuments:   {Spelled: "Vec<TypedDocument<" + placeOfTheSchema + ">>", Declares: "TypedDocument"},
	"variables":      {Spelled: "Vec<Variable>", Declares: "Variable"},
	"verified":       {Spelled: "Verified", Declares: "Verified"},

	readableFiles:        {Spelled: "Option<ReadableFiles>", Declares: "ReadableFiles", Optional: true},
	"optionalStringList": {Spelled: "Option<Vec<String>>", Optional: true},
}

var rustDeclarations = map[string]string{
	"BuiltCommit": `#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CommittedFile {
    pub executable: bool,
    pub content: Vec<u8>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct BuiltCommit {
    pub commit: String,
    pub files: BTreeMap<String, CommittedFile>,
}
`,
	"CommitContent": `#[derive(Debug, Clone, PartialEq, Eq)]
pub enum CommitContent {
    WorkingDirectory,
    OldCommit { commit: String, paths: Vec<String> },
}
`,
	"Fetched": `#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Fetched {
    Fetched { commit: String },
    Empty,
    NotSigned(UnsignedCommit),
    Rewritten { server_commit: Option<String>, own_commits: usize },
    Unreachable { reason: String },
}
`,
	"FileContent": `#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FileContent {
    pub mode: u32,
    pub content: Vec<u8>,
}
`,
	"NamedFile": `#[derive(Debug, Clone, PartialEq, Eq)]
pub struct NamedFile {
    pub path: String,
    pub mode: u32,
    pub content: Vec<u8>,
}
`,
	"ProgramOutput": `#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ProgramOutput {
    pub exit_code: i32,
    pub stdout: Vec<u8>,
    pub stderr: Vec<u8>,
}
`,
	"ReadableFiles": `#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ReadableFiles {
    pub files: Vec<NamedFile>,
    pub unreadable: Vec<UnreadableFile>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct UnreadableFile {
    pub path: String,
    pub reason: String,
}
`,
	"TypedDocument": `#[derive(Debug, Clone, PartialEq)]
pub struct TypedDocument<T> {
    pub path: String,
    pub text: std::sync::Arc<str>,
    pub document: T,
}
`,
	unsignedCommit: `#[derive(Debug, Clone, PartialEq, Eq)]
pub struct UnsignedCommit {
    pub checked_commit: String,
    pub is_checked_out: bool,
    pub trusted_commits: Vec<String>,
    pub count: usize,
    pub commit: String,
    pub date: String,
    pub key: Option<String>,
    pub reason: String,
}
`,
	"Verified": `#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Verified {
    NoCommit,
    NotSigned(UnsignedCommit),
    Signed { commit: String, date: String, key: String },
    SignersInRepository { repository: String, link: Option<String> },
}
`,
	"Variable": `#[derive(Clone, PartialEq, Eq)]
pub struct Variable {
    pub name: String,
    pub value: String,
}

impl std::fmt::Debug for Variable {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(formatter, "Variable({} with a hidden value)", self.name)
    }
}
`,
}

var rustCrates = map[string]Crate{
	"rust-lsp-common": {Name: "rust-lsp-common", Git: "https://github.com/alexandremahdhaoui/rust-lsp-common", Rev: "db01993", Optional: true},
	"rustix":          {Name: "rustix", Version: "1.1", Features: []string{"fs", "process"}, Optional: true},
	"serde":           {Name: "serde", Version: "1", Features: []string{"derive"}},
	"serde_json":      {Name: "serde_json", Version: "1", Features: []string{"float_roundtrip"}},
	"sha2":            {Name: "sha2", Version: "0.11", Optional: true},
	"thiserror":       {Name: "thiserror", Version: "2"},
}

var rustRuntime = parseRuntime(Rust)

type runtimeData struct {
	Header       string
	CratePath    string
	Tool         string
	Imports      []string
	Types        []string
	Kinds        []runtimeKind
	Changes      []string
	Keeps        []string
	Restores     []string
	Impossibles  []string
	States       []string
	StateImports []string
	Journal      bool
	OpenAPI      string
	Schemas      []documenttypes.Type
	Schema       documenttypes.Type
	Command      runtimeCommand

	ReplacesEditedFiles bool
}

type runtimeKind struct {
	Name     string
	Undo     string
	Settings []string
	Takes    []Argument
}

type runtimeCommand struct {
	Name          string
	Module        string
	Settings      []string
	Changes       []runtimeFunction
	Reads         []runtimeFunction
	Requests      []runtimeFunction
	ChangeImports string
	ReadImports   string
	ReadModules   []string

	ReplacesEditedFiles bool
}

type runtimeFunction struct {
	Function string
	Kind     string
	Module   string
	Takes    bool
	OfFiles  bool
	Argument string
	Answers  string
	Schema   string
	Settings []runtimeSetting
}

type runtimeSetting struct {
	Name      string
	Parameter string
}

func (c CommandPorts) RustFiles(header, cratePath string) ([]File, error) {
	if len(c.kinds) == 0 {
		return nil, nil
	}

	data := c.runtimeData(header, cratePath)

	files := []File{
		{Layer: "types", Alias: "run"},
		{Layer: "port", Alias: "failure"},
	}

	if len(data.Changes) > 0 {
		files = append(files, File{Layer: "port", Alias: "run"}, File{Layer: "adapter", Alias: "run_system"})
	}

	if data.Journal {
		files = append(files, File{Layer: "adapter", Alias: "run_journal"})
	}

	helpers := c.helpers(data)
	for _, helper := range helpers {
		files = append(files, File{Layer: "adapter", Alias: helper})
	}

	if slices.Contains(helpers, "run_git") {
		files = append(files, File{Layer: "util", Alias: AddressesOfGit})
	}

	for i := range files {
		if err := c.render(rustRuntime, files[i].Layer+"_"+files[i].Alias+".rs", data, &files[i]); err != nil {
			return nil, err
		}
	}

	for _, kind := range c.kinds {
		file := File{Layer: "adapter", Alias: rustname.Snake(kind.Kind)}
		if err := c.render(kind.languages[Rust].body, systemBody, data, &file); err != nil {
			return nil, err
		}

		files = append(files, file)
	}

	documents, err := c.documentFiles(data)
	if err != nil {
		return nil, err
	}

	files = append(files, documents...)

	for _, command := range c.commands {
		rendered, err := c.commandFiles(command, data)
		if err != nil {
			return nil, err
		}

		files = append(files, rendered...)
	}

	return files, nil
}

func RuntimeFile(header, tool, layer, alias string) (File, error) {
	file := File{Layer: layer, Alias: alias}
	err := CommandPorts{}.render(rustRuntime, layer+"_"+alias+".rs", runtimeData{Header: header, CratePath: "crate::", Tool: tool}, &file)

	return file, err
}

func (c CommandPorts) WithSteps() CommandPorts {
	c.withSteps = true

	return c
}

func (c CommandPorts) commandFiles(command commandPorts, data runtimeData) ([]File, error) {
	if len(command.functions) == 0 {
		return nil, nil
	}

	data.Command = command.runtimeCommand(data.CratePath)
	module := data.Command.Module

	files := []File{{Layer: "types", Alias: module + "_ports"}}
	templates := []string{"types_ports.rs"}

	if len(data.Command.Reads) > 0 {
		files = append(files, File{Layer: "port", Alias: module + "_reads"}, File{Layer: "adapter", Alias: module + "_reads_system"})
		templates = append(templates, "port_reads.rs", "adapter_reads_system.rs")
	}

	for i := range files {
		if err := c.render(rustRuntime, templates[i], data, &files[i]); err != nil {
			return nil, err
		}
	}

	return files, nil
}

func (c CommandPorts) render(source *template.Template, name string, data runtimeData, file *File) error {
	var buffer bytes.Buffer
	if err := source.ExecuteTemplate(&buffer, name, data); err != nil {
		return fmt.Errorf("rendering the %s %s of the commands: %w", file.Layer, file.Alias, err)
	}

	file.Origin = file.Layer + "_" + file.Alias
	file.Content = c.steps(buffer.String())

	return nil
}

func (c CommandPorts) steps(content string) string {
	kept := []string{}

	for _, line := range strings.Split(content, "\n") {
		text, marked := strings.CutPrefix(strings.TrimSpace(line), "@step ")

		switch {
		case !marked:
			kept = append(kept, line)
		case !c.withSteps:
		case strings.HasPrefix(text, `"`):
			kept = append(kept, "crate::steps::before(&format!("+text+"))?;")
		default:
			kept = append(kept, `crate::steps::before(&format!("`+text+`"))?;`)
		}
	}

	return strings.Join(kept, "\n")
}

func (c CommandPorts) runtimeData(header, cratePath string) runtimeData {
	data := runtimeData{Header: header, CratePath: cratePath, Tool: c.tool, OpenAPI: c.openAPI, Schemas: c.types}
	declared := map[string]bool{}

	for _, kind := range c.kinds {
		name := rustname.Pascal(kind.Kind)
		held := runtimeKind{Name: name, Undo: kind.Undo}

		for _, setting := range sortedKeys(kind.Settings) {
			held.Settings = append(held.Settings, rustname.Snake(setting))
		}

		for _, argument := range kind.Takes {
			spelled := rustTypes[argument.Type]
			held.Takes = append(held.Takes, Argument{Name: argument.Name, Type: spelled.Spelled})
			declared[spelled.Declares] = true
		}

		declared[rustTypes[kind.Answers].Declares] = true
		if kind.Answers == typedDocuments || kind.Answers == readableFiles {
			declared[namedFile] = true
		}

		if kind.checksSignatures() {
			declared[unsignedCommit] = true
		}

		data.Kinds = append(data.Kinds, held)
		data.ReplacesEditedFiles = data.ReplacesEditedFiles || kind.ReplacesEditedFiles()

		for _, state := range kind.languages[Rust].States {
			data.States = append(data.States, state)
			data.StateImports = append(data.StateImports, rustname.Snake(kind.Kind)+"::"+state)
		}

		switch kind.Undo {
		case UndoKeep:
			data.Keeps = append(data.Keeps, name)
		case UndoRestore:
			data.Restores = append(data.Restores, name)
		case UndoImpossible:
			data.Impossibles = append(data.Impossibles, name)
		}
	}

	data.Changes = slices.Concat(data.Keeps, data.Restores, data.Impossibles)
	data.Journal = len(data.Keeps)+len(data.Restores) > 0

	slices.Sort(data.Changes)

	if declared["BuiltCommit"] {
		data.Imports = append(data.Imports, "std::collections::BTreeMap")
	}

	if len(data.Changes) > 0 {
		data.Imports = append(data.Imports, "std::path::PathBuf")
	}

	for _, name := range sortedKeys(declared) {
		if name != "" {
			data.Types = append(data.Types, rustDeclarations[name])
		}
	}

	return data
}

func (c CommandPorts) helpers(data runtimeData) []string {
	names := map[string]bool{"run_names": true}

	for _, kind := range c.kinds {
		for _, helper := range kind.languages[Rust].Helpers {
			names[helper] = true
		}
	}

	if len(data.Changes) > 0 {
		names["run_programs"] = true
	}

	if data.Journal {
		names["run_files"] = true
	}

	return sortedKeys(names)
}

func (c commandPorts) runtimeCommand(cratePath string) runtimeCommand {
	held := runtimeCommand{Name: rustname.Pascal(c.name), Module: rustname.Snake(c.name), Settings: c.settings()}
	changes, reads, modules := map[string]bool{"Change": true}, map[string]bool{}, map[string]bool{}

	for _, function := range c.functions {
		kind := rustname.Pascal(function.kind.Kind)

		entry := runtimeFunction{
			Function: function.name,
			Kind:     kind,
			Module:   rustname.Snake(function.kind.Kind),
			Takes:    len(function.kind.Takes) > 0,
			Argument: function.rustArgument(),
			Answers:  function.answers(cratePath),
			Schema:   function.schema(),
		}

		for _, setting := range sortedKeys(function.kind.Settings) {
			if function.kind.Settings[setting].Type != settingOfASchema {
				entry.Settings = append(entry.Settings, runtimeSetting{Name: rustname.Snake(setting), Parameter: rustname.Snake(function.parameters[setting])})
			}
		}

		if function.kind.Undo != "" {
			changes[kind], changes[kind+"Change"] = true, true
			held.Changes = append(held.Changes, entry)
			held.ReplacesEditedFiles = held.ReplacesEditedFiles || function.kind.ReplacesEditedFiles()

			continue
		}

		modules[entry.Module] = true
		held.Reads = append(held.Reads, entry)

		if entry.Takes {
			held.Requests = append(held.Requests, entry)
			reads[kind] = true
		}

		if declared := rustTypes[function.kind.Answers].Declares; declared != "" {
			reads[declared] = true
		}
	}

	if function, isThere := c.readingFiles(); isThere {
		reads[namedFile] = true
		held.Reads = append(held.Reads, runtimeFunction{
			Function: nameOfReadingFiles, Module: rustname.Snake(function.kind.Kind), OfFiles: true,
			Argument: argumentOfReadingFiles, Answers: function.answers(cratePath), Schema: function.schema(),
		})
	}

	held.ChangeImports = rustImports(sortedKeys(changes))
	held.ReadImports = rustImports(sortedKeys(reads))
	held.ReadModules = sortedKeys(modules)

	return held
}

func (f portFunction) rustArgument() string {
	if len(f.kind.Takes) == 0 {
		return ""
	}

	return "request: " + rustname.Pascal(f.kind.Kind)
}

type ReadingFunction struct {
	RustMethod

	Kind string
}

func (c CommandPorts) RustReads(name, cratePath string) ([]ReadingFunction, string) {
	functions := []ReadingFunction{}

	for _, command := range c.commands {
		if command.name != name {
			continue
		}

		for _, function := range command.functions {
			if function.kind.Undo != "" {
				continue
			}

			method := RustMethod{Name: function.name, Args: function.rustArgument(), Answers: function.answers(cratePath)}
			functions = append(functions, ReadingFunction{RustMethod: method, Kind: function.kind.Kind})
		}

		if function, isThere := command.readingFiles(); isThere {
			method := RustMethod{Name: nameOfReadingFiles, Args: argumentOfReadingFiles, Answers: function.answers(cratePath)}
			functions = append(functions, ReadingFunction{RustMethod: method, Kind: function.kind.Kind})
		}

		return functions, command.runtimeCommand(cratePath).ReadImports
	}

	return nil, ""
}

func rustImports(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}

	return "{" + strings.Join(names, ", ") + "}"
}
