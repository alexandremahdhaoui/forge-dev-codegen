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
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/kindkeys"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

func TestAFunctionKindThatBreaksTheContractIsRefusedNamingTheFaultAndTheAllowedValues(t *testing.T) {
	for _, tc := range []struct{ name, kind, file, old, new, want string }{
		{"an undo of an unknown value", "writeFile", "kind.yaml", "undo: restore", "undo: maybe", `its undo is "maybe", undo is one of keep, restore, impossible, a kind without the key only reads`},
		{"a change that answers", "writeFile", "kind.yaml", "undo: restore", "undo: restore\nanswers: string", "it changes something, so it takes at least one argument and answers nothing"},
		{"a read that answers nothing", "readFile", "kind.yaml", "answers: optionalFile", "", "it only reads and answers \"\", an answer is one of boolean, builtCommit"},
		{"a function that reads an unknown setting", "readFile", "kind.yaml", "{directory}", "{path}", `function: "read_file_in_{path}" reads {path}, a text here reads one of directory`},
		{"a function without a setting", "readFile", "kind.yaml", "read_file_in_{directory}", "read_file", "a function is lowercase letters, digits and underscores with at least one setting in braces"},
		{"a function with a capital letter", "readFile", "kind.yaml", "read_file_in", "readFile_in", `its function is "readFile_in_{directory}"`},
		{"a setting of an unknown type", "readFile", "kind.yaml", "type: directory", "type: file", `setting "directory": its type is "file", a type is one of directory, program, schema`},
		{"a schema without typed documents", "readTypedDocuments", "kind.yaml", "answers: typedDocuments", "answers: string", "the answer typedDocuments and one setting of the type schema belong together"},
		{"typed documents without a schema", "readFile", "kind.yaml", "answers: optionalFile", "answers: typedDocuments", "the answer typedDocuments and one setting of the type schema belong together"},
		{"typed documents as an argument", "readFile", "kind.yaml", "type: string", "type: typedDocuments", `argument path: its type is "typedDocuments", a type is one of boolean`},
		{"a setting that reads a schema", "readFile", "kind.yaml", "type: directory", "oneProperty: string", "oneProperty and everyProperty belong to a kind of a server"},
		{"an argument of an unknown type", "readFile", "kind.yaml", "type: string", "type: text", `argument path: its type is "text", a type is one of boolean`},
		{"an argument named twice", "readFile", "kind.yaml", "  - name: path\n    type: string\n", "  - name: path\n    type: string\n  - name: path\n    type: string\n", `argument 1: its name is "path", each name is lowercase letters, digits and underscores and occurs once`},
		{"a key of a server", "readFile", "kind.yaml", "takes:", "fails: true\ntakes:", "it names a function, and fails, methods and adapters belong to a kind of a server"},
		{"a setting with an underscore", "readFile", "kind.yaml", "  directory:\n", "  home_directory:\n", "a name is camel case such as signersDirectory and no word of Rust, and request is taken"},
		{"no setting", "readFile", "kind.yaml", "spec:\n  directory:\n    type: directory\n", "", "its spec holds no setting, a function reaches the outside through a directory or a program"},
		{"an unknown helper", "readFile", "rust/language.yaml", "- run_files", "- files", `names the helper "files", the helpers are run_cron, run_documents, run_files, run_git, run_git_commits, run_git_signatures, run_listing, run_names, run_programs`},
		{"an unknown crate", "readFile", "rust/language.yaml", "- rustix\n", "- nix\n", `needs the crate "nix", the known crates are rust-lsp-common, rustix, serde, serde_json, sha2, thiserror`},
		{"a state of a kind that only reads", "readFile", "rust/language.yaml", "helpers:", "states:\n  - Something\nhelpers:", "names states, only a kind with undo restore has them"},
		{"a case with an unknown argument", "readFile", "cases.yaml", "path: deep/file", "name: file", "it passes name, the kind takes path"},
		{"a case that leaves out an argument", "readFile", "cases.yaml", "takes:\n        path: deep/file", "takes: {}", "it leaves out path, the kind takes path"},
		{"a read that shows a change", "readFile", "cases.yaml", `answers: "0640 hello"`, "shows: []", "it names answers or refuses, exactly one of them"},
		{"a change without the words of its list", "writeFile", "kind.yaml", "shows:\n  - \"create {directory}/\"\n  - \"change {directory}/\"\n", "", "it changes something and has no shows, shows holds the words that a command prints for this change"},
		{"a read that shows words", "readFile", "kind.yaml", "answers: optionalFile", "answers: optionalFile\nshows:\n  - \"read {directory}/\"", "it only reads, and shows belongs to a kind that changes something"},
		{"words that no case shows", "writeFile", "kind.yaml", "  - \"create {directory}/\"\n", "  - \"create {directory}/\"\n  - \"make {directory}/\"\n", `cases.yaml: no case shows "make {directory}/", which shows of kind.yaml promises`},
		{"a case whose words are missing", "writeFile", "kind.yaml", "  - \"create {directory}/\"\n", "", "shows a change without the words change {directory}/ of kind.yaml"},
		{"words with an unknown setting", "writeFile", "kind.yaml", "create {directory}/", "create {path}/", `shows: "create {path}/" reads {path}, a text here reads one of directory`},
		{"a check without its text", "writeFile", "cases.yaml", "          prints: hello\n", "", "an entry of then names run and prints, both of them"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := kindkeys.FilesOf(t, embedded, tc.kind)
			file := tc.kind + "/" + tc.file

			broken := strings.Replace(string(files[file].Data), tc.old, tc.new, 1)
			if broken == string(files[file].Data) {
				t.Fatalf("%s never held %q, the fixture moved", file, tc.old)
			}

			files[file] = &fstest.MapFile{Data: []byte(broken)}

			_, err := Load(files)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "the port kind "+tc.kind) {
				t.Fatalf("want a refusal of the kind %s carrying %q, got %v", tc.kind, tc.want, err)
			}
		})
	}
}

func writeFileCell(ports ...CommandPort) CommandCell {
	return CommandCell{
		Tool: "sample",
		Parameters: []Parameter{
			{Name: "homeDir", Format: cellmanifest.FormatDirectory},
			{Name: "home-dir", Format: cellmanifest.FormatDirectory},
			{Name: "crontabProgram", Format: cellmanifest.FormatProgram},
			{Name: "language", Format: "string"},
		},
		Commands: []Command{{Name: "apply", Ports: ports}},
	}
}

func TestAPortOfACommandThatNamesNoParameterOfTheToolIsRefusedNamingTheAllowedValues(t *testing.T) {
	in := func(kind string, settings map[string]string) CommandCell {
		return writeFileCell(CommandPort{Kind: kind, Settings: settings})
	}

	twice := writeFileCell(
		CommandPort{Kind: "writeFile", Settings: map[string]string{"directory": "homeDir"}},
		CommandPort{Kind: "writeFile", Settings: map[string]string{"directory": "home-dir"}},
	)

	badTool, badCommand, sameModule := writeFileCell(), writeFileCell(), writeFileCell()
	badTool.Tool = "Sample Tool"
	badCommand.Commands[0].Name = "4you"
	sameModule.Commands = []Command{{Name: "dryRun"}, {Name: "dry-run"}}

	for _, tc := range []struct {
		name string
		cell CommandCell
		want string
	}{
		{"an unknown kind", in("deleteFile", nil), `command "apply": port 0: the kind is "deleteFile", the kinds of a command are editFile, gitBuildCommit, gitBuildMerge`},
		{"a kind of a server", in("countUp", nil), `the kind "countUp" belongs to a server, the kinds of a command are editFile, gitBuildCommit`},
		{"a kind without a body in Rust", in("callEngineTool", map[string]string{"directory": "homeDir"}), "the kind callEngineTool has no rust body, the languages are go"},
		{"an unknown setting", in("writeFile", map[string]string{"directory": "homeDir", "mode": "homeDir"}), `writeFile holds the setting "mode" in its spec, its settings are directory`},
		{"a missing setting", in("writeFile", nil), "writeFile names no directory in its spec, directory is a parameter with format: directory"},
		{"a value that is a path", in("writeFile", map[string]string{"directory": "/home"}), `writeFile names "/home" as its directory, which is no parameter of the tool, the parameters are homeDir, home-dir, crontabProgram, language`},
		{"a parameter that is no directory", in("writeFile", map[string]string{"directory": "language"}), `that parameter has the format "string", write format: directory`},
		{"a directory in place of a program", in("readCronTable", map[string]string{"program": "homeDir"}), `that parameter has the format "directory", write format: program`},
		{"a missing schema", in("readTypedDocuments", map[string]string{"directory": "homeDir"}), "readTypedDocuments names no schema in its spec, schema is the name of a schema of the OpenAPI document"},
		{"a schema that is no name", in("readTypedDocuments", map[string]string{"directory": "homeDir", "schema": "my menu"}), `readTypedDocuments names "my menu" as its schema, the name of a schema starts with an upper case letter and holds letters and digits`},
		{"two entries with one function", twice, "two ports lead to the function write_file_in_home_dir, first writeFile with directory homeDir and then writeFile with directory home-dir, a command names each function once"},
		{"a tool with a capital letter", badTool, `the tool is named "Sample Tool", a name is lowercase letters, digits and dashes`},
		{"a command that Rust cannot spell", badCommand, `the command "4you" has no name that Rust can spell`},
		{"two commands with one module", sameModule, `the commands "dryRun" and "dry-run" lead to one name dry_run`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := embeddedTable(t).ResolveCommands(Rust, tc.cell)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal carrying %q, got %v", tc.want, err)
			}
		})
	}
}

func TestAKindOfACommandInAServerIsRefusedNamingTheKindsOfAServer(t *testing.T) {
	_, err := embeddedTable(t).Resolve(Rust, layoutports.Spec{Name: "Files", Kind: "writeFile", Adapters: &[]string{"system"}}, nil, nil)

	want := `port "Files" is of kind "writeFile", which belongs to a command, the kinds of a server are countUp, createUuid, readClock, readConfig, verifyToken`
	if err == nil || err.Error() != want {
		t.Fatalf("want the refusal %q, got %v", want, err)
	}
}

func TestTheShownWordsOfAPortNameTheParametersOfTheTool(t *testing.T) {
	for want, port := range map[string]CommandPort{
		"create {homeDir}/ | change {homeDir}/": {Kind: "writeFile", Settings: map[string]string{"directory": "homeDir"}},
		"start {editor}":                        {Kind: "runProgram", Settings: map[string]string{"program": "editor"}},
		"":                                      {Kind: "readFile", Settings: map[string]string{"directory": "homeDir"}},
	} {
		if got := strings.Join(embeddedTable(t).ShownWords(port), " | "); got != want {
			t.Errorf("%s shows %q, want %q", port.Kind, got, want)
		}
	}
}

func everyChangeOfOneDirectoryAndOneProgram() []CommandPort {
	return []CommandPort{
		{Kind: "gitClone", Settings: map[string]string{"directory": "homeDir", "program": "crontabProgram"}},
		{Kind: "gitMoveBranch", Settings: map[string]string{"directory": "homeDir", "program": "crontabProgram"}},
		{Kind: "gitPush", Settings: map[string]string{"directory": "homeDir", "program": "crontabProgram"}},
		{Kind: "removeFile", Settings: map[string]string{"directory": "homeDir"}},
		{Kind: "removeManagedFile", Settings: map[string]string{"directory": "homeDir"}},
		{Kind: "removeOtherManagedFiles", Settings: map[string]string{"directory": "homeDir"}},
		{Kind: "runProgram", Settings: map[string]string{"program": "crontabProgram"}},
		{Kind: "writeCronTable", Settings: map[string]string{"program": "crontabProgram"}},
		{Kind: "writeFile", Settings: map[string]string{"directory": "homeDir"}},
		{Kind: "writeManagedFile", Settings: map[string]string{"directory": "homeDir"}},
	}
}

func TestEveryKindOfAChangeShowsItsOwnWordsAndNamesItsTarget(t *testing.T) {
	table := embeddedTable(t)
	ports := everyChangeOfOneDirectoryAndOneProgram()
	owners := map[string]string{}

	for _, name := range sortedKeys(table.Functions().kinds) {
		if table.kinds[name].Undo != "" && !slices.ContainsFunc(ports, func(port CommandPort) bool { return port.Kind == name }) {
			t.Errorf("the kind %s changes something and is missing in this test", name)
		}
	}

	for _, port := range ports {
		for _, words := range table.ShownWords(port) {
			if owner, taken := owners[words]; taken {
				t.Errorf("%s and %s show the same words %q", owner, port.Kind, words)
			}

			owners[words] = port.Kind

			isBeforeATarget := strings.HasSuffix(words, " ")
			if !isBeforeATarget && !strings.Contains(words, "{homeDir}") && !strings.Contains(words, "{crontabProgram}") {
				t.Errorf("the words %q of %s name no target and have no space for one", words, port.Kind)
			}
		}
	}

	if _, err := table.ResolveCommands(Rust, writeFileCell(ports...)); err != nil {
		t.Errorf("one command cannot hold every change: %v", err)
	}
}

func TestTwoPortsOfACommandThatShowTheSameWordsAreRefused(t *testing.T) {
	table := embeddedTable(t)
	table.kinds = maps.Clone(table.kinds)
	other := table.kinds["writeManagedFile"]
	other.Shows = []string{"create"}
	table.kinds["writeManagedFile"] = other

	_, err := table.ResolveCommands(Rust, writeFileCell(
		CommandPort{Kind: "writeFile", Settings: map[string]string{"directory": "homeDir"}},
		CommandPort{Kind: "writeManagedFile", Settings: map[string]string{"directory": "homeDir"}},
	))

	want := `command "apply": writeFile with directory homeDir shows "create {homeDir}/" and writeManagedFile with directory homeDir shows "create", so nobody can tell the two changes apart`
	if err == nil || err.Error() != want {
		t.Fatalf("want %q\ngot  %v", want, err)
	}
}

func resolved(t *testing.T, cell CommandCell) CommandPorts {
	t.Helper()

	ports, err := embeddedTable(t).ResolveCommands(Rust, cell)
	if err != nil {
		t.Fatalf("resolving the ports: %v", err)
	}

	return ports
}

func TestATwoCommandToolSharesOneRunAndEachCommandGetsOnlyItsOwnFunctions(t *testing.T) {
	cell := writeFileCell(CommandPort{Kind: "writeFile", Settings: map[string]string{"directory": "homeDir"}})
	cell.Commands = append(cell.Commands,
		Command{Name: "showTable", Ports: []CommandPort{{Kind: "readCronTable", Settings: map[string]string{"program": "crontabProgram"}}}},
		Command{Name: "version"},
	)
	ports := resolved(t, cell)

	if !ports.Changes() {
		t.Error("a tool with writeFile changes something, and Changes answers false")
	}

	for name, want := range map[string]CommandUse{
		"apply":     {Changes: true, Settings: []string{"home_dir"}},
		"showTable": {Reads: true, Settings: []string{"crontab_program"}},
		"version":   {Settings: []string{}},
	} {
		if got := ports.Command(name); !reflect.DeepEqual(got, want) {
			t.Errorf("the command %s uses %+v, want %+v", name, got, want)
		}
	}

	files, err := ports.RustFiles(sampleHeader, "crate::cli::")
	if err != nil {
		t.Fatalf("rendering: %v", err)
	}

	names := []string{}
	for _, file := range files {
		names = append(names, file.Layer+"/"+file.Alias)
	}

	slices.Sort(names)

	want := []string{
		"adapter/read_cron_table", "adapter/run_cron", "adapter/run_files", "adapter/run_journal", "adapter/run_names", "adapter/run_programs", "adapter/run_system",
		"adapter/show_table_reads_system", "adapter/write_file", "port/failure", "port/run", "port/show_table_reads",
		"types/apply_ports", "types/run", "types/show_table_ports",
	}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("the files are %v, want %v", names, want)
	}
}

func TestAToolWithoutPortsGetsNoFileAndNeedsNoCrate(t *testing.T) {
	ports := resolved(t, writeFileCell())

	files, err := ports.RustFiles(sampleHeader, "crate::")
	if err != nil || len(files) > 0 || len(ports.Crates()) > 0 || ports.Changes() {
		t.Fatalf("want nothing for a tool without ports, got %v files, %v crates and %v", len(files), ports.Crates(), err)
	}
}

func TestACrateEntersCargoTomlOnlyWhenAUsedKindNeedsItAndTheRefusalPrintsTheLine(t *testing.T) {
	cron := resolved(t, writeFileCell(CommandPort{Kind: "readCronTable", Settings: map[string]string{"program": "crontabProgram"}}))
	files := resolved(t, writeFileCell(CommandPort{Kind: "readFile", Settings: map[string]string{"directory": "homeDir"}}))

	root := t.TempDir()
	manifest := filepath.Join(root, "Cargo.toml")
	writeFile(t, manifest, "[dependencies]\nthiserror = \"2\"\n")

	if err := cron.CheckCrates(root); err != nil {
		t.Errorf("a tool that only reads the cron table needs no more crate, got %v", err)
	}

	err := files.CheckCrates(root)
	want := "the port kinds readFile need the crate rustix, add this line to " + manifest + ` under [dependencies]: rustix = { version = "1.1", features = ["fs", "process"], optional = true }, and list "dep:rustix" under the feature layer-adapter`

	if err == nil || err.Error() != want {
		t.Errorf("want the refusal %q, got %v", want, err)
	}
}
