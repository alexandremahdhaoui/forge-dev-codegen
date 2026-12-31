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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	clipboard = "src/adapter/clipboard_system/"
	facts     = "src/adapter/directory_facts_linux/"
	notebook  = "src/adapter/notebook_memory/"

	ofTheClipboard = `runConcreteFunctions port "Clipboard": ` + clipboard
	ofTheFacts     = `runConcreteFunctions port "DirectoryFacts": ` + facts

	structOfTheClipboard = "pub struct ClipboardSystem { .. }, and each field starts with pub(super)"
	openOfTheClipboard   = "pub fn open(config: ClipboardSystemConfig) -> Result<ClipboardSystem, Cause>"
	readOfTheClipboard   = "pub fn read(adapter: &ClipboardSystem) -> Result<Option<String>, Cause>"
	writeOfTheClipboard  = "pub fn write(adapter: &ClipboardSystem, text: &str) -> Result<(), Cause>"
	countOfTheFacts      = "pub fn entry_count(adapter: &DirectoryFactsLinux, path: &str) -> Result<i64, Cause>"
)

func pasteProgram(t *testing.T) string {
	t.Helper()

	root := programtest.Copy(t, programWithConcreteFunctions)

	files, err := programtest.GenerateCell(t, root, "driver/cli")
	if err != nil {
		t.Fatal(err)
	}

	for path, content := range files {
		programtest.Write(t, root, path, content)
	}

	return root
}

func TestEveryMissingPartOfAnAdapterIsNamedWithItsSignatureInOneRun(t *testing.T) {
	root := pasteProgram(t)

	for _, name := range []string{"adapter", "open", "read", "write"} {
		if err := os.Remove(filepath.Join(root, clipboard, name+".rs")); err != nil {
			t.Fatal(err)
		}
	}

	programtest.Write(t, root, facts+"entry_count.rs", "\n")

	files, err := programtest.GenerateRoot(t, root)

	want := strings.Join([]string{
		"writing the root: " + ofTheClipboard + "adapter.rs is missing, create the file with " + structOfTheClipboard,
		ofTheClipboard + "open.rs is missing, create the file with " + openOfTheClipboard,
		ofTheClipboard + "read.rs is missing, create the file with " + readOfTheClipboard,
		ofTheClipboard + "write.rs is missing, create the file with " + writeOfTheClipboard,
		ofTheFacts + "entry_count.rs does not hold the expected code, write " + countOfTheFacts,
	}, "\n")

	if err == nil || err.Error() != want || len(files) != 0 {
		t.Fatalf("the generator writes %d files and answers\n%v\nwant\n%s", len(files), err, want)
	}
}

func TestAFunctionWithAnotherSignatureIsRefusedBeforeTheCompiler(t *testing.T) {
	for name, test := range map[string]struct{ file, old, replacement, want string }{
		"another struct":           {clipboard + "adapter.rs", "ClipboardSystem", "SystemClipboard", structOfTheClipboard},
		"a private struct":         {clipboard + "adapter.rs", "pub struct", "struct", structOfTheClipboard},
		"a private function":       {clipboard + "write.rs", "pub fn", "fn", writeOfTheClipboard},
		"an async function":        {clipboard + "write.rs", "pub fn", "pub async fn", writeOfTheClipboard},
		"another answer":           {facts + "entry_count.rs", "Result<i64", "Result<u32", countOfTheFacts},
		"another type of types":    {notebook + "places.rs", "Vec<Place>", "Vec<Mood>", "pub fn places(adapter: &NotebookMemory) -> Result<Vec<crate::types::place::Place>, Cause>"},
		"another error":            {clipboard + "write.rs", "Result<(), Cause>", "Result<(), String>", writeOfTheClipboard},
		"a missing parameter":      {clipboard + "write.rs", ", text: &str", "", writeOfTheClipboard},
		"another parameter":        {clipboard + "write.rs", "text: &str", "text: String", writeOfTheClipboard},
		"open of another struct":   {clipboard + "open.rs", "Result<ClipboardSystem,", "Result<arboard::Clipboard,", openOfTheClipboard},
		"a function in a comment":  {clipboard + "write.rs", "pub fn write", "/* pub fn write", writeOfTheClipboard},
		"a function in a function": {clipboard + "write.rs", "pub fn write", "pub fn other() { pub fn write", writeOfTheClipboard},
	} {
		t.Run(name, func(t *testing.T) {
			root := pasteProgram(t)
			programtest.Change(t, root, test.file, test.old, test.replacement)

			_, err := programtest.GenerateRoot(t, root)
			if want := test.file + " does not hold the expected code, write " + test.want; err == nil || !strings.HasSuffix(err.Error(), want) {
				t.Fatalf("got  %v\nwant %s", err, want)
			}
		})
	}
}

func TestAFunctionMaySpellItsSignatureWithOtherNamesPathsAndLines(t *testing.T) {
	root := pasteProgram(t)
	programtest.Change(t, root, facts+"entry_count.rs",
		"pub fn entry_count(adapter: &DirectoryFactsLinux, path: &str) -> Result<i64, Cause> {",
		"pub fn entry_count(\n    adapter: & super::DirectoryFactsLinux,\n    path: &str,\n) -> std::result::Result<i64,crate::port::failure::Cause>\n{")
	programtest.Change(t, root, clipboard+"open.rs", "_config:", "mut _config:")

	if _, err := programtest.GenerateRoot(t, root); err != nil {
		t.Fatal(err)
	}
}

const (
	ownDirectory = "            config:\n              root:\n                type: string\n                format: directory\n" +
		"                default: \"{homeDir}\"\n                description: Directory that holds every path\n"
	sharedDirectory = "            directory: homeDir\n"
)

func TestAnAdapterReadsADirectoryOfTheProgramWithoutASecondSetting(t *testing.T) {
	root := pasteProgram(t)
	programtest.Change(t, root, "controllers.yaml", ownDirectory, sharedDirectory)

	files, err := programtest.GenerateRoot(t, root)
	if err != nil {
		t.Fatal(err)
	}

	if spec := files[hexrust.ConfigSpecFile]; strings.Contains(spec, "directoryFacts") || !strings.Contains(spec, "homeDir:") {
		t.Errorf("the config spec holds a setting of the adapter or no home directory\n%s", spec)
	}

	for _, named := range []string{"homeDirectory", "path", "stateDir"} {
		root := pasteProgram(t)
		programtest.Change(t, root, "controllers.yaml", ownDirectory, "            directory: "+named+"\n")

		_, err := programtest.GenerateRoot(t, root)

		want := `runConcreteFunctions port "DirectoryFacts": adapter "linux": its directory is "` + named + `", and no parameter with format: directory has this name, the names are homeDir`
		if err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

func TestAHelperFileIsMountedWithoutADeclaration(t *testing.T) {
	root := pasteProgram(t)
	programtest.Write(t, root, clipboard+"extra.rs", "pub fn extra() {}\n")

	files, err := programtest.GenerateRoot(t, root)
	if err != nil {
		t.Fatal(err)
	}

	const want = "\n#[forbid(dead_code)]\nmod adapter;\n#[forbid(dead_code)]\nmod extra;\n#[forbid(dead_code)]\nmod locked;\n"
	if content := files[clipboard+"mod.rs"]; !strings.Contains(content, want) {
		t.Fatalf("mod.rs does not mount the helper file\n%s", content)
	}
}

func TestACellInTheDirectoryOfAConcreteAdapterIsRefusedByName(t *testing.T) {
	root := pasteProgram(t)
	programtest.Change(t, root, "forge-dev.yaml", "    - driver/cli\n", "    - driver/cli\n    - adapter/clipboard_system\n")
	programtest.Write(t, root, clipboard+"forge-dev.yaml", "name: clipboard_system\n")
	programtest.Write(t, root, clipboard+"zz_generated_cell.yaml", "version: \"1\"\ncell: clipboard_system\ngenerator: a test\n")

	const want = `mounting cell "adapter/clipboard_system": a port of the kind runConcreteFunctions uses the same directory, rename one of them`
	if _, err := programtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}

func TestAnAdapterThatDoesNotFitItsProgramIsRefusedByName(t *testing.T) {
	for name, test := range map[string]struct{ file, old, replacement, want string }{
		"a method with a word of Rust": {
			"controllers.yaml", "- name: read\n", "- name: match\n", `runConcreteFunctions port "Clipboard": the method "match" is reserved, Rust has a meaning for this name`,
		},
		"a kind with a wrong name": {
			"controllers.yaml", "kind: runConcreteFunctions\n        name: Clipboard\n", "kind: runConcreteFunction\n        name: Clipboard\n",
			`port "Clipboard" is of kind "runConcreteFunction", the kinds are callInParallel, callTool, countUp,`,
		},
		"a crate that Cargo.toml misses": {
			"Cargo.toml", "thiserror = \"2\"\n", "", "names no thiserror under [dependencies]",
		},
		"a file that is no module": {
			clipboard + "Copy.rs", "", "", "mounting src/adapter/clipboard_system/Copy.rs: the name is no module of Rust",
		},
		"a file of an adapter that looks generated": {
			clipboard + "zz_generated_extra.rs", "", "", "mounting src/adapter/clipboard_system/zz_generated_extra.rs: only a generated file starts with zz_generated, and no generator writes this file, rename the file",
		},
		"a pure function that looks generated": {
			"src/util/zz_generated_extra.rs", "", "", "mounting src/util/zz_generated_extra.rs: only a generated file starts with zz_generated",
		},
		"two ports that give the same directory": {
			"controllers.yaml", "      - kind: runConcreteFunctions\n        name: Clipboard\n",
			"      - kind: runConcreteFunctions\n        name: CLIPBOARD\n        adapters:\n          - system\n        spec:\n          methods:\n            - name: read\n" +
				"      - kind: runConcreteFunctions\n        name: Clipboard\n",
			"two declarations of controllers.yaml both give the file src/port/zz_generated_clipboard.rs, rename one of them",
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := pasteProgram(t)

			if test.old == "" {
				programtest.Write(t, root, test.file, "\n")
			} else {
				programtest.Change(t, root, test.file, test.old, test.replacement)
			}

			_, err := programtest.GenerateRoot(t, root)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}
