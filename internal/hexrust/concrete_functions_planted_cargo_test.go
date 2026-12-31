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

package hexrust_test

import (
	"context"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargotest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layercheck"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	readFunction  = "pub fn read(adapter: &ClipboardSystem) -> Result<Option<String>, Cause> {\n"
	countFunction = "pub fn entry_count(adapter: &DirectoryFactsLinux, path: &str) -> Result<i64, Cause> {\n"

	readsHosts      = "    let _ = std::fs::read(\"/etc/hosts\");\n"
	pasteController = "src/controller/paste_controller.rs"
	lineEnds        = "src/util/line_ends.rs"
	readFile        = clipboard + "read.rs"
	countFile       = facts + "entry_count.rs"
)

type fileChange struct{ file, before, text string }

func (p fileChange) into(t *testing.T, root string) {
	t.Helper()

	if p.before == "" {
		programtest.Write(t, root, p.file, p.text)

		return
	}

	programtest.Change(t, root, p.file, p.before, p.text)
}

func after(file, place, text string) fileChange { return fileChange{file, place, place + text} }

func outsideTest(lines string) fileChange {
	return fileChange{"tests/outside.rs", "", "#![allow(unused_imports)]\n" + lines}
}

func compilerAnswer(t *testing.T, root string) string {
	t.Helper()

	out, err := cargo(t, root, "check", "--tests")
	if err == nil {
		return ""
	}

	return out
}

func layerAnswer(t *testing.T, root string) string {
	t.Helper()

	cargotest.ShareLibraries(t, root, "layer-check")

	failures, err := layercheck.Check(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}

	answer := ""
	for _, failure := range failures {
		answer += failure.Run + "\n" + failure.Output + "\n"
	}

	return answer
}

func TestEveryPlantedMistakeInAConcreteFunctionIsRefused(t *testing.T) {
	t.Parallel()

	const clear = "impl ClipboardSystem {\n    pub(super) fn clear(&self) -> u8 {\n        1\n    }\n}\n"

	for name, test := range map[string]struct {
		plants []fileChange
		answer func(t *testing.T, root string) string
		wants  []string
	}{
		"other code names the files and the struct": {
			[]fileChange{outsideTest("use paste::adapter::clipboard_system::locked::locked;\nuse paste::adapter::clipboard_system::read::read;\nuse paste::adapter::clipboard_system::ClipboardSystem;\n")},
			compilerAnswer,
			[]string{"module `locked` is private", "module `read` is private", "struct `ClipboardSystem` is private"},
		},
		"other code uses the struct behind the port": {
			[]fileChange{
				{clipboard + "adapter.rs", "pub(super)", "pub"},
				after(readFile, readFunction, "    let _ = adapter.clear();\n"),
				{readFile, "pub fn read(", strings.ReplaceAll(clear, "pub(super)", "pub") + "\npub fn read("},
				outsideTest("use paste::adapter::clipboard_system::{self, ClipboardSystemConfig};\n\n#[test]\nfn planted() {\n    let clipboard = clipboard_system::new(ClipboardSystemConfig {}).unwrap();\n    let _ = clipboard.clear();\n    let _ = &clipboard.clipboard;\n}\n"),
			},
			compilerAnswer,
			[]string{"no method named `clear`", "no field `clipboard`"},
		},
		"a function that nobody can prove in a command with readOnly: true": {
			[]fileChange{
				{"src/driver/cli/cli.yaml", "    calls: Paste.holds\n", "    calls: Paste.holds\n    mcp:\n      enabled: false\n      readOnly: true\n"},
				{pasteController, "PasteMethods, PastePorts}", "PasteMethods, PasteReadOnlyPorts}"},
				{pasteController, "ports: &PastePorts, input", "ports: &PasteReadOnlyPorts, input"},
			},
			compilerAnswer,
			[]string{
				"nobody can prove that this function of Clipboard only reads", "ports.clipboard.read()",
				"nobody can prove that this function of ClipboardVersion only reads", "ports.clipboard_version.number()",
				"a command with readOnly: true cannot call this function",
			},
		},
		"a private field": {
			[]fileChange{{clipboard + "adapter.rs", "pub(super) ", ""}},
			compilerAnswer,
			[]string{"field `clipboard` of struct `ClipboardSystem` is private"},
		},
		"functions that nobody calls": {
			[]fileChange{{readFile, "pub fn read(", clear + "\npub fn extra() {}\n\npub fn read("}},
			compilerAnswer,
			[]string{"method `clear` is never used", "function `extra` is never used"},
		},
		"work of a port kind": {
			[]fileChange{
				after(readFile, readFunction, readsHosts),
				after(countFile, countFunction, "    use std::fs as files;\n    let _ = files::read(\"/etc/hosts\");\n    let _ = std::process::Command::new(\"df\").output();\n"),
				{facts + "wanted_path.rs", "    adapter.root", readsHosts + "    adapter.root"},
				after(lineEnds, "-> String {\n", "    let _ = std::fs::read_dir(\"/\");\n"),
			},
			layerAnswer,
			[]string{
				readFile + ":7: std::fs::read, a port of the kind readFile or readFiles or readReadableFiles does this, declare the port in controllers.yaml",
				countFile + ":7: std::fs::read, a port of the kind readFile or readFiles or readReadableFiles does this",
				countFile + ":8: std::process::Command::new, a port of the kind",
				facts + "wanted_path.rs:6: std::fs::read",
				lineEnds + ":2: std::fs::read_dir, only an adapter does this",
			},
		},
		"work of a port kind on Windows": {
			[]fileChange{{"src/adapter/clipboard_version_windows/number.rs", "    match unsafe", readsHosts + "    let _ = std::os::windows::fs::symlink_file(\"a\", \"b\");\n    match unsafe"}},
			layerAnswer,
			[]string{
				"src/adapter/clipboard_version_windows/number.rs:7: std::fs::read",
				"src/adapter/clipboard_version_windows/number.rs:8: std::os::windows::fs::symlink_file, only the generated adapter of a port kind does this",
			},
		},
		"a change of a file": {
			[]fileChange{
				after(countFile, countFunction, "    let _ = std::fs::remove_dir_all(\"/planted\");\n    let _ = std::os::unix::fs::symlink(\"/a\", \"/b\");\n    let _ = std::fs::set_times(\"/a\", std::fs::FileTimes::new());\n"),
			},
			layerAnswer,
			[]string{
				countFile + ":6: std::fs::remove_dir_all, only the generated adapter of a port kind does this",
				countFile + ":7: std::os::unix::fs::symlink, only the generated adapter of a port kind does this",
				countFile + ":8: std::fs::set_times, only the generated adapter of a port kind does this",
			},
		},
		"adapters in other layers": {
			[]fileChange{
				{pasteController, "use crate::util", "use crate::adapter::clipboard_system as _;\nuse arboard as _;\nuse crate::util"},
				{lineEnds, "pub fn with", "use crate::adapter::clipboard_system as _;\nuse arboard as _;\n\npub fn with"},
			},
			layerAnswer,
			[]string{
				"src/util alone\n", "the feature layer-controller\n", lineEnds + ":1:", lineEnds + ":2:", pasteController + ":4:", pasteController + ":5:",
				"found an item that was configured out", "unresolved import `arboard`",
			},
		},
		"unsafe code in other layers": {
			[]fileChange{
				after(pasteController, "ControllerError> {\n", "        let _ = unsafe { std::mem::zeroed::<u8>() };\n"),
				after(lineEnds, "-> String {\n", "    let _ = unsafe { std::mem::zeroed::<u8>() };\n"),
			},
			compilerAnswer,
			[]string{pasteController + ":8:", lineEnds + ":2:", "usage of an `unsafe` block"},
		},
		"a crate that layer-adapter does not list": {
			[]fileChange{{"Cargo.toml", `"dep:arboard", `, ""}},
			layerAnswer,
			[]string{"the feature layer-adapter\n", "arboard"},
		},
		"a crate that Cargo.toml does not list": {
			[]fileChange{{"Cargo.toml", "arboard = { version = \"3.6\", default-features = false, optional = true }\n", ""}, {"Cargo.toml", `"dep:arboard", `, ""}},
			compilerAnswer,
			[]string{"`arboard`", "cargo add arboard"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := programtest.Copy(t, programWithConcreteFunctions)

			for _, planted := range test.plants {
				planted.into(t, root)
			}

			programtest.Build(t, root)

			answer := test.answer(t, root)
			for _, want := range test.wants {
				if !strings.Contains(answer, want) {
					t.Errorf("nothing prints %q\n%s", want, answer)
				}
			}
		})
	}
}

func TestAPersonMayAddHelpersToAConcreteFunction(t *testing.T) {
	t.Parallel()

	root := programtest.Copy(t, programWithConcreteFunctions)

	for _, planted := range []fileChange{
		{clipboard + "extra.rs", "", "pub fn extra() -> u8 {\n    1\n}\n"},
		after(readFile, readFunction, "    struct Guard(u8);\n    impl Drop for Guard {\n        fn drop(&mut self) {\n            self.0 = 0;\n        }\n    }\n"+
			"    let _guard = Guard(super::extra::extra() + near() + adapter.clear());\n"),
		{readFile, "pub fn read(", "fn near() -> u8 {\n    1\n}\n\nimpl ClipboardSystem {\n    pub(super) fn clear(&self) -> u8 {\n        1\n    }\n}\n\npub fn read("},
		after(countFile, countFunction, "    let _ = arboard::Error::ContentNotAvailable;\n"),
	} {
		planted.into(t, root)
	}

	programtest.Build(t, root)

	if out, err := cargo(t, root, "clippy", "--all-targets", "--", "-D", "warnings"); err != nil {
		t.Fatalf("clippy refuses a helper: %v\n%s", err, out)
	}

	programtest.CheckLayers(t, root)
}
