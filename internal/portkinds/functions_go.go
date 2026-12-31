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

package portkinds

import (
	"bytes"
	"fmt"
	"go/token"
	"path"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	Go = "go"

	placeOfGoTypes    = "internal/types/runtypes"
	placeOfGoAdapters = "internal/adapter/runadapter"
	filePrefixOfGo    = "zz_generated."
	typesInAdapters   = "runtypes."
	builtCommitInGo   = "*BuiltCommit"
)

var goTypes = map[string]string{
	"boolean":        "bool",
	"builtCommit":    builtCommitInGo,
	"bytes":          "[]byte",
	"commitContent":  "CommitContent",
	"fetched":        "Fetched",
	"mode":           "uint32",
	"optionalFile":   "*FileContent",
	"optionalFiles":  "[]NamedFile",
	"optionalString": "*string",
	"programOutput":  "*ProgramOutput",
	"seconds":        "int64",
	"string":         "string",
	"stringList":     "[]string",
	"variables":      "[]Variable",
	"verified":       "Verified",

	readableFiles:        "*ReadableFiles",
	"optionalStringList": "[]string",

	typedDocuments: "[]TypedDocument[" + placeOfTheSchema + "]",
}

var goRuntime = parseRuntime(Go)

type GoProgram struct {
	Header string
	Module string
	Types  string
}

func (p GoProgram) TypesPackage() string { return path.Base(p.Types) }

type goData struct {
	GoProgram

	Tool           string
	OpenAPI        string
	Documents      []goDocument
	HidesVariables bool
	Kinds          []goKind
	Changes        bool
	Journal        bool
	Planned        []string
	Impossibles    []string
	States         []goState
	Command        goCommand

	ReplacesEditedFiles bool
}

type goState struct{ Name, Type string }

func (d goData) BuildsCommits() bool {
	return slices.ContainsFunc(d.Kinds, func(k goKind) bool { return k.Answers == builtCommitInGo })
}

func (d goData) ChecksSignatures() bool {
	return slices.ContainsFunc(d.Kinds, func(k goKind) bool {
		return k.Answers == goTypes["fetched"] || k.Answers == goTypes["verified"]
	})
}

func (d goData) NamesFiles() bool {
	return slices.ContainsFunc(d.Kinds, func(k goKind) bool {
		return slices.Contains([]string{goTypes["optionalFiles"], goTypes[readableFiles], goTypes[typedDocuments]}, k.Answers)
	})
}

type goKind struct {
	Name     string
	Undo     string
	Answers  string
	Settings []runtimeSetting
	Takes    []Argument
}

type goCommand struct {
	Name     string
	Settings []string
	Changes  []goFunction
	Reads    []goFunction

	ReplacesEditedFiles bool
}

type goFunction struct {
	TakesName string
	TakesType string
	OfFiles   bool
	Function  string
	Kind      string
	Body      string
	Answers   string
	Schema    string
	Settings  []runtimeSetting
	Arguments []string
}

func (c goCommand) ReadsDocuments() bool {
	return slices.ContainsFunc(c.Reads, func(f goFunction) bool { return f.Schema != "" })
}

func checkGoTypes(k Kind) error {
	words := []string{}
	for _, argument := range k.Takes {
		words = append(words, argument.Type)
	}

	if k.Undo == "" {
		words = append(words, k.Answers)
	}

	for _, word := range words {
		if goTypes[word] == "" {
			return fmt.Errorf("the type %q has no form in Go, the types are %s", word, list(sortedKeys(goTypes)))
		}
	}

	return nil
}

func (c CommandPorts) CheckLibraries(root string) error {
	for _, kind := range c.kinds {
		if err := gomodule.CheckLibraries(root, "the port kind "+kind.Kind, kind.languages[Go].Crates[systemBody]...); err != nil {
			return err
		}
	}

	return nil
}

func (c CommandPorts) GoFiles(program GoProgram) ([]File, error) {
	if len(c.kinds) == 0 {
		return nil, nil
	}

	data, err := c.goData(program)
	if err != nil {
		return nil, err
	}

	files := []File{}

	add := func(source *template.Template, name, place, file string) error {
		var buffer bytes.Buffer
		if err := source.ExecuteTemplate(&buffer, name, data); err != nil {
			return fmt.Errorf("rendering %s of the functions: %w", file, err)
		}

		files = append(files, File{Origin: path.Join(place, filePrefixOfGo+file+".go"), Content: c.goSteps(buffer.String())})

		return nil
	}

	if err := add(goRuntime, "types_run.go.tmpl", placeOfGoTypes, "run"); err != nil {
		return nil, err
	}

	if len(data.Documents) > 0 {
		if err := add(goRuntime, "types_documents.go.tmpl", strings.TrimPrefix(program.Types, program.Module+"/"), "documents"); err != nil {
			return nil, err
		}
	}

	names := c.goRuntimeFiles(data)
	for _, name := range names {
		if err := add(goRuntime, "adapter_"+name+".go.tmpl", placeOfGoAdapters, name); err != nil {
			return nil, err
		}
	}

	if slices.Contains(names, "git") {
		if err := add(goRuntime, "util_addresses.go.tmpl", "internal/util/addresses", "addresses"); err != nil {
			return nil, err
		}
	}

	for _, kind := range c.kinds {
		if err := add(kind.languages[Go].body, systemBody, placeOfGoAdapters, rustname.Snake(kind.Kind)); err != nil {
			return nil, err
		}
	}

	for _, command := range c.commands {
		if len(command.functions) == 0 {
			continue
		}

		data.Command = command.goCommand(program.TypesPackage())
		name := rustname.Snake(command.name)

		if err := add(goRuntime, "types_ports.go.tmpl", placeOfGoTypes, name+"_ports"); err != nil {
			return nil, err
		}

		if len(data.Command.Reads) == 0 {
			continue
		}

		if err := add(goRuntime, "adapter_reads.go.tmpl", placeOfGoAdapters, name+"_reads"); err != nil {
			return nil, err
		}
	}

	return files, nil
}

func (c CommandPorts) goSteps(content string) string {
	kept := []string{}

	for _, line := range strings.Split(content, "\n") {
		text, marked := strings.CutPrefix(strings.TrimSpace(line), "@step ")

		switch {
		case !marked:
			kept = append(kept, line)
		case c.withSteps:
			kept = append(kept, "if err := beforeStep("+text+"); err != nil {\nreturn err\n}")
		}
	}

	return strings.Join(kept, "\n")
}

func (c CommandPorts) goRuntimeFiles(data goData) []string {
	names := map[string]bool{"paths": true}

	for _, kind := range c.kinds {
		for _, helper := range kind.languages[Go].Helpers {
			names[helper] = true
		}
	}

	if data.Changes {
		names["reasons"], names["run"] = true, true
	}

	if len(data.Impossibles) > 0 {
		names["programs"] = true
	}

	if data.Journal {
		for _, file := range []string{"files", "journal", "managed", "rename_darwin", "rename_linux", "writes"} {
			names[file] = true
		}
	}

	return sortedKeys(names)
}

func (c CommandPorts) goData(program GoProgram) (goData, error) {
	documents, err := c.goDocuments()
	if err != nil {
		return goData{}, err
	}

	data := goData{GoProgram: program, Tool: c.tool, OpenAPI: c.openAPI, Documents: documents}

	for _, kind := range c.kinds {
		held := goKind{Name: rustname.Pascal(kind.Kind), Undo: kind.Undo, Answers: goTypes[kind.Answers]}

		for _, setting := range sortedKeys(kind.Settings) {
			held.Settings = append(held.Settings, runtimeSetting{Name: rustname.Pascal(setting)})
		}

		for _, argument := range kind.Takes {
			held.Takes = append(held.Takes, Argument{Name: rustname.Pascal(argument.Name), Type: goTypes[argument.Type]})
			data.HidesVariables = data.HidesVariables || argument.Type == "variables"
		}

		data.Kinds = append(data.Kinds, held)
		data.ReplacesEditedFiles = data.ReplacesEditedFiles || kind.ReplacesEditedFiles()

		for _, state := range kind.languages[Go].States {
			data.States = append(data.States, goState{Name: rustname.Pascal(state), Type: state})
		}

		switch kind.Undo {
		case UndoKeep, UndoRestore:
			data.Planned = append(data.Planned, held.Name)
		case UndoImpossible:
			data.Impossibles = append(data.Impossibles, held.Name)
		}
	}

	data.Journal = len(data.Planned) > 0
	data.Changes = data.Journal || len(data.Impossibles) > 0

	return data, nil
}

type GoReadingFunction struct {
	Kind      string
	Signature string
}

func (c CommandPorts) GoReads(name, typesPackage string) []GoReadingFunction {
	functions := []GoReadingFunction{}

	for _, command := range c.commands {
		if command.name != name {
			continue
		}

		for _, function := range command.goCommand(typesPackage).Reads {
			functions = append(functions, GoReadingFunction{Kind: function.Body, Signature: function.Signature()})
		}
	}

	return functions
}

func (f goFunction) Signature() string {
	taken := ""
	if f.TakesName != "" {
		taken = ", " + f.TakesName + " " + f.TakesType
	}

	return f.Function + "(ctx context.Context" + taken + ") (" + f.Answers + ", error)"
}

func (c commandPorts) goCommand(typesPackage string) goCommand {
	held := goCommand{Name: rustname.Pascal(c.name)}
	for _, setting := range c.settings() {
		held.Settings = append(held.Settings, rustname.Pascal(setting))
	}

	for _, function := range c.functions {
		entry := goFunction{
			Function: rustname.Pascal(function.name),
			Kind:     rustname.Pascal(function.kind.Kind),
			Body:     function.kind.Kind,
			Schema:   function.schema(),
		}

		if len(function.kind.Takes) > 0 {
			entry.TakesName, entry.TakesType = "request", typesInAdapters+entry.Kind
		}

		entry.Answers = strings.ReplaceAll(goTypes[function.kind.Answers], placeOfTheSchema, typesPackage+"."+entry.Schema)

		if name := strings.TrimLeft(entry.Answers, "*[]"); token.IsExported(name) {
			entry.Answers = strings.TrimSuffix(entry.Answers, name) + typesInAdapters + name
		}

		for _, setting := range sortedKeys(function.kind.Settings) {
			if function.kind.Settings[setting].Type == settingOfASchema {
				entry.Arguments = append(entry.Arguments, configgen.Quote(entry.Schema), readerOf(entry.Schema))
				continue
			}

			parameter := rustname.Pascal(function.parameters[setting])
			entry.Settings = append(entry.Settings, runtimeSetting{Name: rustname.Pascal(setting), Parameter: parameter})
			entry.Arguments = append(entry.Arguments, "r.settings."+parameter)
		}

		if function.kind.Undo != "" {
			held.Changes = append(held.Changes, entry)
			held.ReplacesEditedFiles = held.ReplacesEditedFiles || function.kind.ReplacesEditedFiles()
		} else {
			held.Reads = append(held.Reads, entry)
		}
	}

	if function, isThere := c.readingFiles(); isThere {
		schema := function.schema()
		held.Reads = append(held.Reads, goFunction{
			TakesName: "files", TakesType: "[]" + typesInAdapters + namedFile,
			Function: rustname.Pascal(nameOfReadingFiles), Kind: rustname.Pascal(function.kind.Kind), Body: function.kind.Kind, OfFiles: true,
			Answers: "[]" + typesInAdapters + "TypedDocument[" + typesPackage + "." + schema + "]", Schema: schema,
			Arguments: []string{configgen.Quote(schema), readerOf(schema)},
		})
	}

	slices.SortFunc(held.Reads, func(a, b goFunction) int { return strings.Compare(a.Function, b.Function) })

	return held
}
