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

package clippylist

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
)

const (
	namesPrefix = "std-"
	namesSuffix = ".txt"

	writeVariable  = "WRITE_STD_FUNCTIONS"
	sourceVariable = "RUST_STD_SOURCE"
)

func read(t *testing.T, file string) string {
	t.Helper()

	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("reading %s: %v", file, err)
	}

	return string(content)
}

func embeddedKinds(t *testing.T) portkinds.Table {
	t.Helper()

	kinds, err := portkinds.Embedded()
	if err != nil {
		t.Fatalf("reading the port kinds: %v", err)
	}

	return kinds
}

func forbiddenNames(t *testing.T) map[string]bool {
	t.Helper()

	entries, err := entriesOf(base, embeddedKinds(t).Owners(portkinds.Rust))
	if err != nil {
		t.Fatalf("joining the list: %v", err)
	}

	names := map[string]bool{}
	for _, one := range entries {
		names[one.Path] = true
	}

	return names
}

func recordedVersions(t *testing.T) []string {
	t.Helper()

	files, err := filepath.Glob(filepath.Join("testdata", namesPrefix+"*"+namesSuffix))
	if err != nil || len(files) == 0 {
		t.Fatalf("listing the recorded versions of Rust: %v, %v", files, err)
	}

	return files
}

func missingFrom(recorded string, forbidden map[string]bool, harmless []string) []string {
	missing := []string{}

	for _, line := range strings.Split(strings.TrimSpace(recorded), "\n") {
		name, reach, _ := strings.Cut(line, " ")
		if reach != startsFromNothing || forbidden[name] || contains(harmless, name) {
			continue
		}

		missing = append(missing, name)
	}

	return missing
}

func contains(names []string, name string) bool {
	at := sort.SearchStrings(names, name)

	return at < len(names) && names[at] == name
}

func TestEveryStandardFunctionThatNeedsNoValueIsForbiddenOrNamedHarmless(t *testing.T) {
	harmless := strings.Fields(read(t, "testdata/harmless.txt"))
	sort.Strings(harmless)

	for _, file := range recordedVersions(t) {
		for _, name := range missingFrom(read(t, file), forbiddenNames(t), harmless) {
			t.Errorf("%s holds %s, add it to base.yaml, to owns of a port kind or to testdata/harmless.txt", file, name)
		}
	}
}

func TestANewStandardFunctionIsReportedByName(t *testing.T) {
	recorded := "std::fs::shred " + startsFromNothing + "\nstd::fs::write " + startsFromNothing + "\nstd::fs::File::sync_all " + needsAValue + "\n"

	want := []string{"std::fs::shred"}
	if got := missingFrom(recorded, forbiddenNames(t), nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("the missing functions are %v, want %v", got, want)
	}
}

func TestEveryForbiddenStandardFunctionExistsInARecordedVersionOfRust(t *testing.T) {
	recorded := ""
	for _, file := range recordedVersions(t) {
		recorded += read(t, file)
	}

	for name := range forbiddenNames(t) {
		if !strings.HasPrefix(name, "std::") || strings.HasSuffix(name, "!") {
			continue
		}

		if !strings.Contains(recorded, name+" ") && !strings.Contains(recorded, name+"::") {
			t.Errorf("no recorded version of Rust holds %s", name)
		}
	}
}

func TestTheRecordedFunctionsMatchTheRustVersionThatCompilesTheServices(t *testing.T) {
	rustc, err := exec.LookPath("rustc")
	if err != nil {
		t.Skip("rustc is not on PATH")
	}

	answer := func(args ...string) string {
		out, err := exec.Command(rustc, args...).Output()
		if err != nil {
			t.Fatalf("asking rustc %v: %v", args, err)
		}

		return strings.TrimSpace(string(out))
	}

	version := strings.Fields(answer("--version"))[1]
	file := filepath.Join("testdata", namesPrefix+version+namesSuffix)

	source := os.Getenv(sourceVariable)
	if source == "" {
		source = filepath.Join(answer("--print", "sysroot"), "lib", "rustlib", "src", "rust", "library", "std", "src")
	}

	_, sourceErr := os.Stat(source)
	_, recordedErr := os.Stat(file)

	if sourceErr != nil && recordedErr != nil {
		t.Fatalf("no file %s and no source of Rust %s in %s. set %s to library/std/src of the rust-src archive of this version, set %s=1 and run the test again", file, version, source, sourceVariable, writeVariable)
	}

	if sourceErr != nil {
		return
	}

	functions, err := functionsOfStd(source)
	if err != nil {
		t.Fatal(err)
	}

	if os.Getenv(writeVariable) != "" {
		if err := os.WriteFile(file, []byte(render(functions)), 0o644); err != nil {
			t.Fatalf("writing %s: %v", file, err)
		}

		return
	}

	if recordedErr != nil || read(t, file) != render(functions) {
		t.Fatalf("%s differs from the source of Rust %s in %s, set %s=1 and run the test again", file, version, source, writeVariable)
	}
}

func TestTheFileNamesTheKindThatDoesTheWorkOfAForbiddenFunction(t *testing.T) {
	content, err := Content(embeddedKinds(t))
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"# Code generated by hexagonal-rust (forge-dev-codegen). DO NOT EDIT.\n",
		"disallowed-methods = [\n",
		`  { path = "std::time::SystemTime::now", allow-invalid = true, reason = "a port of the kind readClock does this" },` + "\n",
		`  { path = "std::fs::write", allow-invalid = true, reason = "a port of the kind writeFile or writeManagedFile does this" },` + "\n",
		`  { path = "std::fs::read_dir", allow-invalid = true, reason = "only an adapter does this" },` + "\n",
		`  { path = "std::fs::remove_dir_all", allow-invalid = true, reason = "only the generated adapter of a port kind does this" },` + "\n",
		`  { path = "uuid::Uuid::new_v4", allow-invalid = true, reason = "a port of the kind createUuid does this" },` + "\n",
		"disallowed-types = [\n" + `  { path = "aws_lc_rs::rand::SystemRandom", `,
		"disallowed-macros = [\n" + `  { path = "std::dbg", `,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("the file holds no %q\n%s", want, content)
		}
	}
}

func TestOnlyAFunctionThatChangesNoFileStandsInTheListOfFiles(t *testing.T) {
	files, err := FunctionsForFiles()
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		"std::fs::File", "std::fs::canonicalize", "std::fs::read_dir", "std::fs::read_link", "std::os::unix::fs::chroot",
		"std::path::Path::canonicalize", "std::path::Path::is_dir", "std::path::Path::is_symlink", "std::path::Path::read_dir",
		"std::path::Path::read_link", "tokio::fs::canonicalize", "tokio::fs::read_dir", "tokio::fs::read_link",
	}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("a concrete function may call\n%v\nwant\n%v", files, want)
	}
}

func TestAFunctionOfAKindLeavesTheBaseListOrIsRefused(t *testing.T) {
	files := fstest.MapFS{}
	files["base.yaml"] = &fstest.MapFile{Data: []byte("owns:\n  - std::fs::write\n")}

	_, err := entriesOf(files["base.yaml"].Data, map[string][]string{"std::fs::write": {"writeManagedFile"}})

	want := "base.yaml names std::fs::write, which the port kind writeManagedFile owns, remove it from base.yaml"
	if err == nil || err.Error() != want {
		t.Fatalf("want the refusal %q, got %v", want, err)
	}
}

func TestAFunctionOfTwoKindsNamesBothKinds(t *testing.T) {
	entries, err := entriesOf([]byte("owns: []\n"), map[string][]string{"std::fs::write": {"appendFile", "writeManagedFile"}})
	if err != nil {
		t.Fatal(err)
	}

	want := []entry{{Path: "std::fs::write", Reason: "a port of the kind appendFile or writeManagedFile does this"}}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("the entries are %v, want %v", entries, want)
	}
}

func TestAnUnknownKeyAndAWrongNameInTheBaseListAreRefused(t *testing.T) {
	for source, want := range map[string]string{
		"owns: []\nskips: []\n": `unknown field "skips"`,
		"owns:\n  - write\n":    `owns names "write", a name is a full path such as std::fs::write`,
	} {
		if _, err := entriesOf([]byte(source), nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want a refusal carrying %q, got %v", want, err)
		}
	}
}
