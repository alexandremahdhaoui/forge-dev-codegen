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
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/kindkeys"
)

func TestEachFunctionThatAKindOwnsNamesThatKind(t *testing.T) {
	owners := embeddedTable(t).Owners(Rust)

	for function, want := range map[string][]string{
		"std::time::SystemTime::now": {"readClock"},
		"std::time::Instant::now":    {"readClock"},
		"uuid::Uuid::new_v4":         {"createUuid"},
		"uuid::Uuid::now_v7":         {"createUuid", "readClock"},
		"rand::random":               {"createUuid"},
		"std::fs::read":              {"readFile", "readFiles", "readReadableFiles"},
		"std::fs::rename":            {"writeFile", "writeManagedFile"},
		"std::fs::remove_file":       {"removeFile", "removeManagedFile", "removeOtherManagedFiles"},
		"rustix::fs::renameat_with":  {"writeFile", "writeManagedFile"},
		"std::fs::File::try_lock":    {"gitClone", "gitMoveBranch", "removeFile", "removeManagedFile", "removeOtherManagedFiles", "writeCronTable", "writeFile", "writeManagedFile"},
		"std::process::Command::new": {"editFile", "gitBuildCommit", "gitBuildMerge", "gitClone", "gitFetch", "gitMoveBranch", "gitPush", "gitReadBranch", "gitReadSkippedFiles", "gitVerifyCommit", "readCronTable", "readProgramOutput", "runProgram", "writeCronTable"},
	} {
		if got := owners[function]; !reflect.DeepEqual(got, want) {
			t.Errorf("the owners of %s are %v, want %v", function, got, want)
		}
	}
}

func TestEveryKindOfACommandOwnsTheFunctionsThatOnlyItsPortMayCall(t *testing.T) {
	for _, kind := range embeddedTable(t).Functions().kinds {
		for name, language := range kind.languages {
			if len(language.Owns) == 0 {
				t.Errorf("the kind %s owns no function in %s, so no linter names the kind", kind.Kind, name)
			}
		}
	}
}

func TestAnOwnedFunctionThatIsNoFullPathOrIsListedTwiceIsRefusedByName(t *testing.T) {
	for _, tc := range []struct{ name, owns, want string }{
		{"a name without its crate", "owns:\n  - now", `owns names "now", a name is a full path such as std::fs::write`},
		{"a path with a call", "owns:\n  - \"std::fs::write()\"", `owns names "std::fs::write()", a name is a full path such as std::fs::write`},
		{"a function listed twice", "owns:\n  - std::fs::write\n  - std::fs::write", `owns names "std::fs::write" twice`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := kindkeys.FilesOf(t, embedded, "countUp")
			files["countUp/rust/language.yaml"] = &fstest.MapFile{Data: []byte("crates:\n  memory: []\n" + tc.owns + "\n")}

			_, err := Load(files)
			if err == nil || !strings.Contains(err.Error(), "the port kind countUp: the language rust: language.yaml "+tc.want) {
				t.Fatalf("want a refusal carrying %q, got %v", tc.want, err)
			}
		})
	}
}
