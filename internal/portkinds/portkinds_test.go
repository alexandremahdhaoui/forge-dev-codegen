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
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/kindkeys"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
)

func embeddedTable(t *testing.T) Table {
	t.Helper()

	table, err := Embedded()
	if err != nil {
		t.Fatalf("reading the embedded table: %v", err)
	}

	return table
}

func TestTheProgramCarriesFiveKindsForServersAndTwentyFiveForCommandsAndEachIsNamedAfterAnAction(t *testing.T) {
	ofServers := []string{"countUp", "createUuid", "readClock", "readConfig", "verifyToken"}
	if got := embeddedTable(t).ofServers().Names(); !reflect.DeepEqual(got, ofServers) {
		t.Errorf("the kinds of servers are %v, want %v", got, ofServers)
	}

	ofCommands := []string{
		"callEngineTool", "editFile", "gitBuildCommit", "gitBuildMerge", "gitClone", "gitFetch", "gitMoveBranch", "gitPush", "gitReadBranch", "gitReadSkippedFiles", "gitVerifyCommit",
		"readCronTable", "readDirectoryNames", "readFile", "readFiles", "readProgramOutput", "readReadableFiles", "readTypedDocuments", "removeFile", "removeManagedFile", "removeOtherManagedFiles", "runProgram",
		"writeCronTable", "writeFile", "writeManagedFile",
	}
	if got := embeddedTable(t).Functions().Names(); !reflect.DeepEqual(got, ofCommands) {
		t.Errorf("the kinds of commands are %v, want %v", got, ofCommands)
	}

	inGo := []string{
		"callEngineTool", "countUp", "createUuid", "editFile", "gitBuildCommit", "gitBuildMerge", "gitClone", "gitFetch", "gitMoveBranch", "gitPush",
		"gitReadBranch", "gitReadSkippedFiles", "gitVerifyCommit", "readClock", "readConfig", "readCronTable", "readDirectoryNames", "readFile", "readFiles", "readProgramOutput", "readReadableFiles", "readTypedDocuments", "removeFile", "removeManagedFile",
		"removeOtherManagedFiles", "runProgram", "verifyToken", "writeCronTable", "writeFile", "writeManagedFile",
	}
	if got := embeddedTable(t).WrittenIn(Go).Names(); !reflect.DeepEqual(got, inGo) {
		t.Errorf("the kinds with a body in Go are %v, want %v", got, inGo)
	}
}

func TestAKindFileThatBreaksTheContractIsRefusedNamingTheFaultAndTheAllowedValues(t *testing.T) {
	for _, tc := range []struct{ name, kind, file, old, new, want string }{
		{"an unknown key", "countUp", "kind.yaml", "methods:", "redo: keep\nmethods:", `kind.yaml: it carries the key "redo", the keys are adapters, answers, fails, function, kind, methods, shows, spec, takes, undo`},
		{"the old name of spec", "readConfig", "kind.yaml", "spec:", "keys:", `kind.yaml: it carries the key "keys", the keys are adapters, answers, fails, function, kind, methods, shows, spec, takes, undo`},
		{"an undo on a kind of a server", "countUp", "kind.yaml", "methods:", "undo: keep\nmethods:", "it holds undo, takes, answers or shows and no function, these keys belong to a kind with a function"},
		{"a setting type on a kind of a server", "readClock", "kind.yaml", "span:\n    oneProperty: integer", "span:\n    type: directory", `setting "span": its type is "directory", the only type of a kind without a function is setting`},
		{"a helper on a kind of a server", "countUp", "rust/language.yaml", "crates:", "helpers:\n  - run_files\ncrates:", "helpers and states belong to a kind with a function"},
		{"a spec with no setting", "readConfig", "kind.yaml", "spec:\n  setting:\n    type: setting", "spec: {}", "its spec holds no setting, leave spec out when there is no setting"},
		{"an adapter spec with no setting", "readClock", "kind.yaml", "system: {}", "system:\n    spec: {}", `adapter "system": its spec holds no setting`},
		{"an unknown key of a method", "countUp", "kind.yaml", "answers: uint64", "answers: uint64\n    slow: true", `methods: entry 0: it carries the key "slow", the keys are answers, name, takes`},
		{"a key that differs only in its capital letter", "countUp", "kind.yaml", "methods:", "Methods:", `it carries the key "Methods"`},
		{"a key with no value", "readClock", "kind.yaml", "system: {}", "system:", "adapters: system: it carries no value"},
		{"a key written twice", "countUp", "kind.yaml", "methods:", "kind: countUp\nmethods:", `mapping key "kind" already defined at line`},
		{"a kind that differs from its directory", "countUp", "kind.yaml", "kind: countUp", "kind: counter", `names the kind "counter", a kind carries the name of its directory "countUp"`},
		{"a type no language spells", "countUp", "kind.yaml", "answers: uint64", "answers: float", `its type is "float", a type is one of string, uint64`},
		{"a property of an unknown type", "readClock", "kind.yaml", "span:\n    oneProperty: integer", "span:\n    oneProperty: boolean", `setting "span": it holds "boolean", a property is one of integer, string`},
		{"a setting with both rules", "readClock", "kind.yaml", "span:\n    oneProperty: integer", "span:\n    oneProperty: integer\n    everyProperty: string", "it names oneProperty, everyProperty or type, exactly one of them"},
		{"a setting that takes the name of a type", "readClock", "kind.yaml", "  span:\n", "  string:\n", `setting "string": the name already has another meaning in kind.yaml`},
		{"an adapter whose settings take the name of a setting of the kind", "verifyToken", "kind.yaml", "subject:\n    everyProperty: string", "jwks:\n    everyProperty: string\n  subject:\n    everyProperty: string", `adapter "jwks": its settings sit below the name "jwks", which a setting of the kind already takes`},
		{"a need on no setting", "verifyToken", "kind.yaml", "needs:\n      subject:", "needs:\n      person:", `it needs properties of "person", which is not a setting with everyProperty`},
		{"an adapter setting of an unknown type", "verifyToken", "kind.yaml", "issuers: stringList", "issuers: list", `setting "issuers": its type is "list", a type is one of string, stringList`},
		{"a config key of an unknown type", "readClock", "kind.yaml", "type: integer", "type: number", `its type is "number", a type is one of string, integer, boolean, duration`},
		{"a text that reads an unknown name", "readClock", "kind.yaml", "The moment the {port}", "The moment the {service}", `reads {service}, a text here reads one of instant, instant.field, instant.property, port, span`},
		{"a config key that is required and has a default", "readClock", "kind.yaml", "default: 0", "default: 0\n        required: true", "it is required or it carries a default, exactly one of them"},
		{"a required config key that is no string", "readClock", "kind.yaml", "default: 0", "required: true", "it is required and of type integer, only a string is required"},
		{"a config key with another wiring key", "verifyToken", "kind.yaml", "wiring: timeLimit", "wiring: longestTime", `config "time_limit": only the config time_limit has the key wiring, with wiring: timeLimit and type: duration and without default and required`},
		{"a time limit with a default", "verifyToken", "kind.yaml", "wiring: timeLimit", "wiring: timeLimit\n        default: 10s", `config "time_limit": only the config time_limit has the key wiring`},
		{"a case that leaves out the time limit", "verifyToken", "cases.yaml", "    time_limit: 1s\n", "", `it leaves out "time_limit", which the adapter jwks requires`},
		{"a case for an unknown adapter", "countUp", "cases.yaml", "adapter: memory", "adapter: disk", `it runs the adapter "disk", the adapters are memory`},
		{"a case for an unknown method", "countUp", "cases.yaml", "method: next", "method: previous", `it calls "previous", the methods are next`},
		{"a case with an unknown config key", "countUp", "cases.yaml", "adapter: memory", "adapter: memory\n  config:\n    start: 1", `it configures "start", the adapter memory reads none`},
		{"a case that expects a random number", "countUp", "cases.yaml", "answers: 1", `random: "#"`, "it expects a random text, and the method next answers uint64"},
		{"a case with two expectations", "createUuid", "cases.yaml", "random:", "answers: a\n      random:", "it names answers, random or refuses, exactly one of them"},
		{"a case that expects a refusal of a kind that never fails", "countUp", "cases.yaml", "answers: 1", "refuses: a sample reason", "kind.yaml never says that the kind fails"},
		{"a case that leaves out a required config key", "readConfig", "cases.yaml", "  config:\n    setting: \"service.test:7000\"\n", "", `it leaves out "setting", which the adapter setting requires`},
		{"a method that takes an entry below settings", "readConfig", "kind.yaml", "    answers: setting", "    answers: setting\n    takes:\n      - name: held\n        type: setting", "argument held of get: its type is an entry below settings, a method only answers it"},
		{"a case with a wrong argument", "verifyToken", "cases.yaml", "offered: not a token", "token: not a token", "it passes token, the method verify takes offered"},
		{"an adapter with no case", "readClock", "cases.yaml", "adapter: system", "adapter: memory", `no case runs the adapter "system"`},
		{"a language file that names an unknown adapter", "countUp", "rust/language.yaml", "memory: []", "disk: []", "language.yaml crates holds the adapters disk, and kind.yaml declares memory"},
		{"a language file with an unknown key", "countUp", "rust/language.yaml", "crates:", "holds: x\ncrates:", `it carries the key "holds", the keys are crates, helpers, owns, states`},
		{"a body with no template for its adapter", "countUp", "rust/body.rs", `define "memory"`, `define "disk"`, "body.rs holds the adapters disk, and kind.yaml declares memory"},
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

func TestAMissingFileOfAKindIsRefusedNamingTheFile(t *testing.T) {
	for file, want := range map[string]string{
		"countUp/cases.yaml":   "reading cases.yaml",
		"countUp/rust/body.rs": "the language rust: reading body.rs",
	} {
		files := kindkeys.FilesOf(t, embedded, "countUp")
		delete(files, file)

		_, err := Load(files)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("without %s: want a refusal carrying %q, got %v", file, want, err)
		}
	}
}

func TestALanguageNoGeneratorWritesIsRefusedNamingTheLanguages(t *testing.T) {
	files := kindkeys.FilesOf(t, embedded, "countUp")
	files["countUp/cobol/language.yaml"] = files["countUp/rust/language.yaml"]

	_, err := Load(files)
	if err == nil || !strings.Contains(err.Error(), "the language cobol: no generator writes it, the languages are go, rust") {
		t.Fatalf("want the languages named, got %v", err)
	}
}

func TestAKindWithNoBodyForTheLanguageIsRefusedNamingItsLanguages(t *testing.T) {
	spec := layoutports.Spec{Name: "Ticks", Kind: "countUp", Adapters: &[]string{"memory"}}

	_, err := embeddedTable(t).Resolve("python", spec, nil, nil)

	want := `port "Ticks": kind countUp has no python body, the languages are go, rust`
	if err == nil || err.Error() != want {
		t.Fatalf("want the refusal %q, got %v", want, err)
	}
}

func TestAnAdapterListedTwiceIsRefused(t *testing.T) {
	spec := layoutports.Spec{Name: "Ticks", Kind: "countUp", Adapters: &[]string{"memory", "memory"}}

	_, err := embeddedTable(t).Resolve(Rust, spec, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "lists the memory adapter twice") {
		t.Fatalf("want the repeated adapter named, got %v", err)
	}
}

func TestASettingOfAKindWithNoSettingsIsRefusedNamingTheKind(t *testing.T) {
	spec := layoutports.Spec{Name: "Ticks", Kind: "countUp", Adapters: &[]string{"memory"}, Settings: map[string]interface{}{"start": 1}}

	_, err := embeddedTable(t).Resolve(Rust, spec, nil, nil)

	want := `countUp port "Ticks" holds the setting start in its spec, the settings of countUp are none`
	if err == nil || err.Error() != want {
		t.Fatalf("want the refusal %q, got %v", want, err)
	}
}

func TestAPropertyThatTakesTheNameOfAConfigKeyIsRefusedInsteadOfReplacingTheConfigKey(t *testing.T) {
	spec := layoutports.Spec{Name: "Doors", Kind: "verifyToken", Adapters: &[]string{"secret"}, Settings: map[string]interface{}{"subject": "Person"}}
	schemas := map[string]Schema{"Person": {Name: "Person", Properties: []Property{{Name: "secret", Field: "secret", Type: "string"}}}}

	_, err := embeddedTable(t).Resolve(Rust, spec, nil, schemas)
	if err == nil || !strings.Contains(err.Error(), `gives its secret adapter the config key "secret" twice, rename the property that takes the name`) {
		t.Fatalf("want the clash named, got %v", err)
	}
}

func TestACrateIsFoundInEveryFormCargoWritesADependency(t *testing.T) {
	manifest := "[package]\nname = \"sample\"\n\n[dependencies]\nserde = \"1\"\ntokio.workspace = true\n\"quoted\" = \"1\"\n\n[dependencies.reqwest]\nversion = \"0.13\"\n\n[dev-dependencies]\nmockall = \"0.15.0\"\n"

	want := []string{"quoted", "reqwest", "serde", "tokio"}
	if got := sortedKeys(dependenciesOf(manifest)); !reflect.DeepEqual(got, want) {
		t.Fatalf("the crates are %v, want %v", got, want)
	}
}

func TestSerdeJsonNeedsTheFeatureThatReadsEveryNumberExactly(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "Cargo.toml")
	want := `the test needs the feature "float_roundtrip" of the crate serde_json, because serde_json changes the last digit of some numbers without this feature. Change the line in ` + manifest + ` under [dependencies], for example to serde_json = { version = "1", features = ["float_roundtrip"] } or serde_json = { workspace = true, features = ["float_roundtrip"] }`

	for dependency, accepted := range map[string]bool{
		"[dependencies]\nserde_json = \"1\"\n":                                                                          false,
		"[dependencies]\nserde_json.workspace = true\n":                                                                 false,
		"[dependencies]\nserde_json = { version = \"1\", features = [\"raw_value\"] }\n":                                false,
		"[dependencies]\nserde_json = \"1\"\nother = { version = \"1\", features = [\"float_roundtrip\"] }\n":           false,
		"[dependencies]\nserde_json = \"1\"\n\n[dev-dependencies]\nserde_json = { features = [\"float_roundtrip\"] }\n": false,
		"[dependencies]\nserde_json = \"1\"\n# serde_json = { features = [\"float_roundtrip\"] }\n":                     false,
		"[dependencies]\nserde_json = { version = \"1\", features = [\"float_roundtrip\"] }\n":                          true,
		"[dependencies]\nserde_json = { workspace = true, features = [\"raw_value\", \"float_roundtrip\"] }\n":          true,
		"[dependencies]\nserde_json = { version = \"1\", features = [\n    \"float_roundtrip\",\n] }\nserde = \"1\"\n":  true,
		"[dependencies]\nserde_json.workspace = true\nserde_json.features = [\"float_roundtrip\"]\n":                    true,
		"[dependencies.serde_json]\nversion = \"1\"\nfeatures = [\"float_roundtrip\"]\n":                                true,
	} {
		writeFile(t, manifest, dependency)

		err := CheckCratesOf(root, "the test", []string{"serde_json"})
		if accepted && err != nil {
			t.Errorf("%q has the feature and is refused: %v", dependency, err)
		}

		if !accepted && (err == nil || err.Error() != want) {
			t.Errorf("%q lacks the feature, want the refusal %q, got %v", dependency, want, err)
		}
	}
}

func TestTheNearestCargoTomlAboveTheCellAnswersForItsCrates(t *testing.T) {
	s, err := sampleOf(embeddedTable(t), "verifyToken")
	if err != nil {
		t.Fatalf("resolving a sample: %v", err)
	}

	root := t.TempDir()
	cell := filepath.Join(root, "src", "rest")

	if err := os.MkdirAll(cell, 0o755); err != nil {
		t.Fatalf("making the cell: %v", err)
	}

	writeFile(t, filepath.Join(root, "Cargo.toml"), "[dependencies]\naws-lc-rs = \"1\"\njsonwebtoken = \"12\"\nreqwest = \"0.13\"\nserde = \"1\"\n")

	err = CheckCrates(cell, []Port{s.port})
	if err == nil || !strings.Contains(err.Error(), filepath.Join(root, "Cargo.toml")+" names no tokio under [dependencies]") {
		t.Fatalf("want the missing crate and the file named, got %v", err)
	}

	writeFile(t, filepath.Join(root, "Cargo.toml"), "[dependencies]\naws-lc-rs = \"1\"\njsonwebtoken = \"12\"\nreqwest = \"0.13\"\nserde = \"1\"\ntokio = \"1\"\n")

	if err := CheckCrates(cell, []Port{s.port}); err != nil {
		t.Fatalf("every crate is declared and the port was refused: %v", err)
	}
}

func TestAnAdapterThatNeedsACrateIsRefusedWhenTheCellHasNoDirectory(t *testing.T) {
	s, err := sampleOf(embeddedTable(t), "verifyToken")
	if err != nil {
		t.Fatalf("resolving a sample: %v", err)
	}

	if err := CheckCrates("", []Port{s.port}); err == nil || !strings.Contains(err.Error(), "the cell names no directory to find Cargo.toml from") {
		t.Fatalf("want the missing directory named, got %v", err)
	}
}
