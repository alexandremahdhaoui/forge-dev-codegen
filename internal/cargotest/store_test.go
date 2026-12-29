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

package cargotest

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	manifest = "[workspace]\n\n[package]\nname = \"sample\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"
	library  = "pub fn answer() -> u32 {\n    42\n}\n"
)

func crateWith(t *testing.T, dependencies, source string) string {
	t.Helper()

	root := t.TempDir()
	earlier := time.Now().Add(-time.Hour)

	for file, content := range map[string]string{"Cargo.toml": manifest + dependencies, "src/lib.rs": source} {
		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := os.Chtimes(path, earlier, earlier); err != nil {
			t.Fatal(err)
		}
	}

	return root
}

func check(t *testing.T, root string) (string, error) {
	t.Helper()

	cmd := exec.Command("cargo", "check")
	cmd.Dir = root

	out, err := cmd.CombinedOutput()

	return string(out), err
}

func checkIn(t *testing.T, shared *store, root string) (string, error) {
	t.Helper()

	place := filepath.Join(shared.directory, "place")

	name := needsOf("manifests", "check")

	needs, known, err := shared.needsOf(name)
	if !known && err == nil {
		needs, err = shared.everything("manifests", "check")
	}

	if err != nil {
		t.Fatal(err)
	}

	if err := shared.lend(place, needs); err != nil {
		t.Fatal(err)
	}

	if err := configure(root, place, needs.Lock); err != nil {
		t.Fatal(err)
	}

	out, failure := check(t, root)

	if err := shared.take(root, place, name); err != nil {
		t.Fatal(err)
	}

	if again, err := check(t, root); failure == nil && (err != nil || strings.Contains(again, "Checking") || strings.Contains(again, "Compiling")) {
		t.Fatalf("the same crate compiles again after its libraries were kept: %v\n%s", err, again)
	}

	if err := removeWithReadOnlyDirectories(place); err != nil {
		t.Fatal(err)
	}

	return out, failure
}

func TestALibraryIsCompiledOnceForAllCratesAndEachCrateIsCheckedItself(t *testing.T) {
	t.Parallel()

	const dependencies = "\n[dependencies]\nlibc = \"0.2\"\nthiserror = \"2\"\n"

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	first, err := checkIn(t, shared, crateWith(t, dependencies, library))
	if err != nil || !strings.Contains(first, "libc v") || !strings.Contains(first, "sample v") {
		t.Fatalf("the first crate compiles no library: %v\n%s", err, first)
	}

	second, err := checkIn(t, shared, crateWith(t, dependencies, library+"\npub fn question() {}\n"))
	if err != nil || strings.Count(second, "Checking ")+strings.Count(second, "Compiling ") != 1 || !strings.Contains(second, "Checking sample v") {
		t.Fatalf("the second crate compiles more than itself: %v\n%s", err, second)
	}

	if strings.Contains(second, "Updating") || strings.Contains(second, "Locking") {
		t.Fatalf("the second crate asks the network for the versions of its libraries\n%s", second)
	}

	wrong, err := checkIn(t, shared, crateWith(t, dependencies, strings.Replace(library, "42", `"42"`, 1)))
	if err == nil || !strings.Contains(wrong, "error[E0308]") {
		t.Fatalf("the error of an older copy is hidden: %v\n%s", err, wrong)
	}
}

func writeBelow(t *testing.T, place string, files map[string]string) {
	t.Helper()

	for file, content := range files {
		path := filepath.Join(place, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

type compiledUnit struct {
	name     string
	number   byte
	content  string
	needs    []byte
	isFailed bool
	since    time.Time
}

func (u compiledUnit) directory() string {
	return fmt.Sprintf("%s-%016x", u.name, u.number)
}

func (u compiledUnit) lentBy(shared *store) compiledUnit {
	u.since = shared.compiled

	return u
}

func compileInto(t *testing.T, place, area string, units ...compiledUnit) {
	t.Helper()

	for _, unit := range units {
		dependencies := make([]string, 0, len(unit.needs))
		for _, needed := range unit.needs {
			dependencies = append(dependencies, fmt.Sprintf(`[1,"needed",false,%d]`, needed))
		}

		fingerprint := filepath.Join(area, ".fingerprint", unit.directory(), "lib-"+unit.name)
		files := map[string]string{
			fingerprint:           fmt.Sprintf("%02x00000000000000", unit.number),
			fingerprint + ".json": `{"deps":[` + strings.Join(dependencies, ",") + `]}`,
			filepath.Join(area, "deps", "lib"+unit.directory()+".rlib"): unit.content,
		}

		if unit.isFailed {
			files[fingerprint] = ""
		}

		writeBelow(t, place, files)

		if unit.since.IsZero() {
			continue
		}

		if err := os.Chtimes(filepath.Join(place, fingerprint+".json"), unit.since, unit.since); err != nil {
			t.Fatal(err)
		}
	}
}

func lockedCrate(t *testing.T, libraries ...string) string {
	t.Helper()

	versions := "[[package]]\nname = \"sample\"\nversion = \"0.1.0\"\n"
	for _, name := range libraries {
		versions += "\n[[package]]\nname = \"" + name + "\"\nsource = \"registry\"\n"
	}

	root := t.TempDir()
	writeBelow(t, root, map[string]string{"Cargo.lock": versions})

	return root
}

func unitsIn(t *testing.T, place, area string) []string {
	t.Helper()

	entries, err := os.ReadDir(filepath.Join(place, area, ".fingerprint"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}

	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	return names
}

func TestATestGetsOnlyTheUnitsThatItsCommandUsesInEachBuildDirectory(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	const layer = "layer-check/layer-util/debug"

	root, place := lockedCrate(t, "near", "far", "other"), t.TempDir()
	near, far := compiledUnit{name: "near", number: 1, needs: []byte{2}}, compiledUnit{name: "far", number: 2}
	unusedNear, other := compiledUnit{name: "near", number: 3}, compiledUnit{name: "other", number: 4}

	compileInto(t, place, "debug", compiledUnit{name: "sample", number: 9, needs: []byte{1}}, near, far.lentBy(shared), unusedNear.lentBy(shared), other.lentBy(shared))
	compileInto(t, place, layer, compiledUnit{name: "sample", number: 8, needs: []byte{2}}, near.lentBy(shared), far.lentBy(shared))

	if err := shared.take(root, place, needsOf("manifests", "build")); err != nil {
		t.Fatal(err)
	}

	needs, known, err := shared.needsOf(needsOf("manifests", "build"))
	if err != nil || !known {
		t.Fatalf("the needs of the command are unknown: %v", err)
	}

	next := t.TempDir()
	if err := shared.lend(next, needs); err != nil {
		t.Fatal(err)
	}

	if got, want := unitsIn(t, next, "debug"), []string{near.directory(), far.directory()}; !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))) {
		t.Errorf("the build gets %v, want %v", got, want)
	}

	if got, want := unitsIn(t, next, layer), []string{far.directory()}; !slices.Equal(got, want) {
		t.Errorf("the check of a layer gets %v, want %v", got, want)
	}
}

func TestABuildForAnotherTargetKeepsItsUnitsAndTheUnitsOfTheHostThatTheyUse(t *testing.T) {
	t.Parallel()

	for _, above := range []string{"", "layer-check/outside/"} {
		shared, err := openStore(t.TempDir(), limit)
		if err != nil {
			t.Fatal(err)
		}

		host, windows, name := above+"debug", above+"x86_64-pc-windows-gnu/debug", needsOf("manifests", "clippy")
		root := lockedCrate(t, "near", "macros", "unused")
		sample := compiledUnit{name: "sample", number: 9, needs: []byte{1}}
		near := compiledUnit{name: "near", number: 1, needs: []byte{2}}
		macros := compiledUnit{name: "macros", number: 2, content: "one"}

		first := t.TempDir()
		compileInto(t, first, host, macros, compiledUnit{name: "unused", number: 3})

		if err := shared.take(root, first, needsOf("others", "clippy")); err != nil {
			t.Fatal(err)
		}

		second := t.TempDir()
		compileInto(t, second, host, compiledUnit{name: "macros", number: 2, content: "two"})
		compileInto(t, second, windows, sample, near)

		if err := shared.take(root, second, name); err != nil {
			t.Fatal(err)
		}

		if _, known, err := shared.needsOf(name); known || err != nil {
			t.Fatalf("%s: a library that needs another copy of a macro is kept: %v", windows, err)
		}

		third := t.TempDir()
		compileInto(t, third, host, macros.lentBy(shared), compiledUnit{name: "unused", number: 3}.lentBy(shared))
		compileInto(t, third, windows, sample, near)

		if err := shared.take(root, third, name); err != nil {
			t.Fatal(err)
		}

		needs, known, err := shared.needsOf(name)
		if !known || err != nil {
			t.Fatalf("%s: the needs of the command are unknown: %v, %v", windows, needs, err)
		}

		want := map[string][]string{host: {macros.directory()}, windows: {near.directory()}}
		if !maps.EqualFunc(needs.Units, want, slices.Equal) {
			t.Errorf("the command needs %v, want %v", needs.Units, want)
		}
	}
}

func TestTwoTestsOfOneCommandJoinTheirUnitsAndTheFirstTestGetsOnlyItsOwnLibraries(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	const layer = "layer-check/layer-util/debug"

	near, far := compiledUnit{name: "near", number: 1}, compiledUnit{name: "far", number: 2}
	both := []string{far.directory(), near.directory()}

	for _, library := range []compiledUnit{near, far} {
		place := t.TempDir()
		for _, area := range []string{"debug", layer} {
			compileInto(t, place, area, compiledUnit{name: "sample", number: 9, needs: []byte{library.number}}, library)
		}

		if err := shared.take(lockedCrate(t, "near", "far"), place, needsOf("manifests", "layer-check")); err != nil {
			t.Fatal(err)
		}
	}

	needs, _, err := shared.needsOf(needsOf("manifests", "layer-check"))
	if err != nil || !slices.Equal(needs.Units["debug"], both) || !slices.Equal(needs.Units[layer], both) {
		t.Fatalf("the second test replaces the units of the first one: %v, %v", needs.Units, err)
	}

	if err := shared.take(lockedCrate(t, "far"), t.TempDir(), needsOf("small", "test")); err != nil {
		t.Fatal(err)
	}

	for _, first := range []struct {
		manifests, command string
		units, areas       []string
	}{
		{"manifests", "check", both, []string{"debug"}},
		{"others", "layer-check", both, []string{"debug", layer}},
		{"small", "build", both[:1], []string{"debug"}},
	} {
		needs, err := shared.everything(first.manifests, first.command)
		if err != nil {
			t.Fatal(err)
		}

		if areas := slices.Sorted(maps.Keys(needs.Units)); !slices.Equal(areas, first.areas) {
			t.Errorf("the first %s of %s gets the build directories %v, want %v", first.command, first.manifests, areas, first.areas)
		}

		for area, units := range needs.Units {
			if !slices.Equal(slices.Sorted(slices.Values(units)), first.units) {
				t.Errorf("the first %s of %s gets %v in %s, want %v", first.command, first.manifests, units, area, first.units)
			}
		}
	}
}

func TestACommandIsKnownOnlyWhenTheStoreHoldsEachOfItsUnits(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	name := needsOf("manifests", "build")
	root, first := lockedCrate(t, "far", "near"), t.TempDir()
	sample := compiledUnit{name: "sample", number: 9, needs: []byte{1}}
	near := compiledUnit{name: "near", number: 1, needs: []byte{2}}

	compileInto(t, first, "debug", compiledUnit{name: "sample", number: 9, needs: []byte{2}}, compiledUnit{name: "far", number: 2, content: "one"})

	if err := shared.take(root, first, needsOf("others", "build")); err != nil {
		t.Fatal(err)
	}

	second := t.TempDir()
	compileInto(t, second, "debug", sample, near, compiledUnit{name: "far", number: 2, content: "two"})

	if err := shared.take(root, second, name); err != nil {
		t.Fatal(err)
	}

	if _, known, err := shared.needsOf(name); known || err != nil {
		t.Fatalf("the command is known although the store lacks a library of it: %v", err)
	}

	needs, err := shared.everything("manifests", "build")
	if err != nil {
		t.Fatal(err)
	}

	third := t.TempDir()
	if err := shared.lend(third, needs); err != nil {
		t.Fatal(err)
	}

	if got, want := unitsIn(t, third, "debug"), []string{"far-0000000000000002"}; !slices.Equal(got, want) {
		t.Fatalf("the next test starts with %v, want %v", got, want)
	}

	compileInto(t, third, "debug", sample, near)

	if err := shared.take(root, third, name); err != nil {
		t.Fatal(err)
	}

	needs, known, err := shared.needsOf(name)
	if err != nil || !known || len(needs.Units["debug"]) != 2 {
		t.Fatalf("the command stays unknown after a test that used the stored libraries: %v, %v", needs, err)
	}
}

func TestAKnownCommandThatLacksLibrariesKnowsAllOfThemAfterTwoRuns(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	name, root := needsOf("manifests", "build"), lockedCrate(t, "broken", "far", "near", "other")
	other, near := compiledUnit{name: "other", number: 4}, compiledUnit{name: "near", number: 2, content: "one"}
	far := compiledUnit{name: "far", number: 1, needs: []byte{2}}
	broken := compiledUnit{name: "broken", number: 5, isFailed: true}

	for _, step := range []struct {
		name  string
		units []compiledUnit
		known []string
	}{
		{needsOf("others", "build"), []compiledUnit{{name: "sample", number: 8, needs: []byte{2}}, near}, []string{near.directory()}},
		{name, []compiledUnit{{name: "sample", number: 9, needs: []byte{4}}, other}, []string{other.directory()}},
		{name, []compiledUnit{{name: "sample", number: 9, needs: []byte{1}}, far, broken, {name: "near", number: 2, content: "two"}, other.lentBy(shared)}, []string{near.directory(), other.directory()}},
		{name, []compiledUnit{{name: "sample", number: 9, needs: []byte{1}}, far, broken, near.lentBy(shared), other.lentBy(shared)}, []string{far.directory(), near.directory(), other.directory()}},
	} {
		place := t.TempDir()
		compileInto(t, place, "debug", step.units...)

		if err := shared.take(root, place, step.name); err != nil {
			t.Fatal(err)
		}

		if needs, _, err := shared.needsOf(step.name); err != nil || !slices.Equal(needs.Units["debug"], step.known) {
			t.Fatalf("the command knows %v, want %v, %v", needs.Units["debug"], step.known, err)
		}
	}
}

func TestTheStoreNeverKeepsACrateWithoutASourceAlsoAfterItLeftTheVersions(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	name, place := needsOf("manifests", "check"), t.TempDir()
	far := compiledUnit{name: "far", number: 2}

	compileInto(t, place, "debug",
		compiledUnit{name: "sample", number: 9, needs: []byte{2, 7}},
		compiledUnit{name: "sample", number: 8, needs: []byte{2, 6}},
		compiledUnit{name: "part", number: 7, needs: []byte{2}},
		compiledUnit{name: "renamed", number: 6, needs: []byte{2}},
		compiledUnit{name: "twice", number: 5, needs: []byte{2}},
		far)

	root := t.TempDir()
	writeBelow(t, root, map[string]string{
		"Cargo.lock": "[[package]]\nname = \"sample\"\n\n[[package]]\nname = \"renamed\"\n\n[[package]]\nname = \"far\"\nsource = \"registry\"\n\n[[package]]\nname = \"twice\"\n\n[[package]]\nname = \"twice\"\nsource = \"registry\"\n",
	})

	if err := shared.take(root, place, name); err != nil {
		t.Fatal(err)
	}

	stored, err := shared.storedUnits()
	if err != nil || !maps.Equal(stored, map[string]bool{far.directory(): true}) {
		t.Errorf("the store keeps a crate that a test may change: %v, %v", stored, err)
	}

	needs, known, err := shared.needsOf(name)
	if !known || err != nil || !slices.Equal(needs.Units["debug"], []string{far.directory()}) {
		t.Errorf("the command needs %v, %v", needs, err)
	}
}

func workspaceWith(t *testing.T, part, source string) string {
	t.Helper()

	root := t.TempDir()
	files := map[string]string{
		"Cargo.toml":         "[workspace]\nmembers = [\"" + part + "\"]\n\n" + strings.TrimPrefix(manifest, "[workspace]\n\n") + "\n[dependencies]\n" + part + " = { path = \"" + part + "\" }\n",
		"src/lib.rs":         "pub use " + part + "::answer;\n",
		part + "/Cargo.toml": "[package]\nname = \"" + part + "\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		part + "/src/lib.rs": source,
		"Cargo.lock":         "version = 4\n\n[[package]]\nname = \"" + part + "\"\nversion = \"0.1.0\"\n\n[[package]]\nname = \"sample\"\nversion = \"0.1.0\"\ndependencies = [\n \"" + part + "\",\n]\n",
	}
	writeBelow(t, root, files)

	earlier := time.Now().Add(-time.Hour)
	for file := range files {
		if err := os.Chtimes(filepath.Join(root, file), earlier, earlier); err != nil {
			t.Fatal(err)
		}
	}

	return root
}

func TestAnErrorInAPathDependencyShowsAlsoAfterAnotherTestRenamedIt(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	place := filepath.Join(shared.directory, "place-of-the-renamed")

	var root string

	for _, part := range []string{"part", "other"} {
		root = workspaceWith(t, part, library)
		if err := configure(root, place, ""); err != nil {
			t.Fatal(err)
		}

		if out, err := check(t, root); err != nil {
			t.Fatalf("checking the workspace with %s: %v\n%s", part, err, out)
		}
	}

	if err := errors.Join(shared.take(root, place, needsOf("renamed", "check")), removeWithReadOnlyDirectories(place)); err != nil {
		t.Fatal(err)
	}

	out, err := checkIn(t, shared, workspaceWith(t, "part", strings.Replace(library, "42", `"42"`, 1)))
	if err == nil || !strings.Contains(out, "error[E0308]") {
		t.Fatalf("an old unit of the path dependency hides its error: %v\n%s", err, out)
	}
}

func TestAFailedCommandNeedsTheLibrariesThatTheCompilerCallNamesAndTheOnesItCompiled(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	const windows = "x86_64-pc-windows-gnu/debug"

	name := needsOf("manifests", "build")
	root := lockedCrate(t, "broken", "far", "macros", "near", "other", "unused")
	far, macros := compiledUnit{name: "far", number: 2}, compiledUnit{name: "macros", number: 3}
	near, other := compiledUnit{name: "near", number: 1, needs: []byte{2}}, compiledUnit{name: "other", number: 4}
	failed := compiledUnit{name: "sample", number: 9, isFailed: true}
	lent := []compiledUnit{near.lentBy(shared), far.lentBy(shared), macros.lentBy(shared), {name: "unused", number: 7, since: shared.compiled}}

	first := t.TempDir()
	compileInto(t, first, "debug", near, far, macros, compiledUnit{name: "unused", number: 7})

	if err := shared.take(root, first, needsOf("others", "build")); err != nil {
		t.Fatal(err)
	}

	alone := t.TempDir()
	compileInto(t, alone, "debug", compiledUnit{name: "sample", number: 9, isFailed: true})

	if err := shared.take(lockedCrate(t), alone, needsOf("alone", "build")); err != nil {
		t.Fatal(err)
	}

	if _, known, err := shared.needsOf(needsOf("alone", "build")); !known || err != nil {
		t.Fatalf("a crate without a library stays unknown after it failed: %v", err)
	}

	for _, step := range []struct {
		name, noted string
		units       []compiledUnit
		known       []string
	}{
		{"a library fails", "", []compiledUnit{failed, {name: "broken", number: 5, isFailed: true}}, nil},
		{"the crate fails beside a crate with an old name", "libnear-0000000000000001.rmeta\nlibrenamed-0000000000000008.rmeta\nliblost-0000000000000066.rmeta\n", []compiledUnit{failed, {name: "renamed", number: 8}}, []string{far.directory(), near.directory()}},
		{"the crate fails after a new library", "", []compiledUnit{failed, other}, []string{far.directory(), near.directory(), other.directory()}},
		{"the crate compiles", "", []compiledUnit{{name: "sample", number: 9, needs: []byte{2, 66}}}, []string{far.directory(), near.directory(), other.directory()}},
	} {
		place := t.TempDir()
		compileInto(t, place, "debug", append(step.units, lent...)...)
		writeBelow(t, place, map[string]string{filepath.Join("debug", librariesOfTheCrate): step.noted})

		if err := shared.take(root, place, name); err != nil {
			t.Fatal(err)
		}

		needs, known, err := shared.needsOf(name)
		if known != (step.known != nil) || !slices.Equal(needs.Units["debug"], step.known) || err != nil {
			t.Fatalf("after %q the command is known: %t, with %v, want %v, %v", step.name, known, needs.Units, step.known, err)
		}

		if needs, err := shared.everything("manifests", "build"); err != nil || !strings.Contains(needs.Lock, `name = "sample"`) {
			t.Fatalf("after %q the versions are gone: %v", step.name, err)
		}
	}

	place := t.TempDir()
	compileInto(t, place, "debug", lent...)
	compileInto(t, place, windows, append(lent[:2:2], failed)...)
	writeBelow(t, place, map[string]string{filepath.Join(windows, librariesOfTheCrate): "libmacros-0000000000000003.so\nlibfar-0000000000000002.rmeta\n"})

	if err := shared.take(root, place, needsOf("manifests", "clippy")); err != nil {
		t.Fatal(err)
	}

	needs, _, err := shared.needsOf(needsOf("manifests", "clippy"))
	if want := map[string][]string{"debug": {macros.directory()}, windows: {far.directory()}}; err != nil || !maps.EqualFunc(needs.Units, want, slices.Equal) {
		t.Fatalf("a failed build for Windows needs %v, want %v, %v", needs.Units, want, err)
	}
}

func TestTheUnitOfAFailedCompilerRunIsNeverKept(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	place := t.TempDir()
	writeBelow(t, place, map[string]string{
		"debug/.fingerprint/good-0123456789abcdef/lib-good":            "0123456789abcdef",
		"debug/.fingerprint/good-0123456789abcdef/lib-good.json":       "{}",
		"debug/.fingerprint/failed-1123456789abcdef/lib-failed":        "",
		"debug/.fingerprint/failed-1123456789abcdef/dep":               "",
		"debug/.fingerprint/started-2123456789abcdef/lib-started":      "",
		"debug/.fingerprint/started-2123456789abcdef/lib-started.json": "{}",
		"debug/.fingerprint/sample-3123456789abcdef/lib-sample":        "fedcba9876543210",
		"debug/.fingerprint/sample-3123456789abcdef/lib-sample.json":   "{}",
		"debug/deps/libgood-0123456789abcdef.rlib":                     "good",
		"debug/deps/libother-4123456789abcdef.rlib":                    "other",
	})

	if err := shared.take(lockedCrate(t, "good"), place, "manifests"); err != nil {
		t.Fatal(err)
	}

	kept, err := filepath.Glob(filepath.Join(shared.directory, "units", "*", "deps", "*"))
	if err != nil || len(kept) != 1 || filepath.Base(kept[0]) != "libgood-0123456789abcdef.rlib" {
		t.Fatalf("the store keeps %v and %v", kept, err)
	}

	units, err := os.ReadDir(filepath.Join(shared.directory, "units"))
	if err != nil || len(units) != 1 {
		t.Fatalf("the store keeps %v and %v", units, err)
	}
}

func TestALibraryThatCargoKeepsInOneDirectoryIsKeptAndLentInTheSameForm(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	const needed = `{"deps":[[1,"needed",false,%d]]}`

	place, name := t.TempDir(), needsOf("manifests", "check")
	writeBelow(t, place, map[string]string{
		"debug/build/near-lib/0000000000000001/fingerprint/lib-near_lib":               "0100000000000000",
		"debug/build/near-lib/0000000000000001/fingerprint/lib-near_lib.json":          fmt.Sprintf(needed, 2),
		"debug/build/near-lib/0000000000000001/out/libnear_lib-0000000000000001.rmeta": "near",
		"debug/build/far/0000000000000002/fingerprint/run-build-script":                "0200000000000000",
		"debug/build/far/0000000000000002/fingerprint/run-build-script.json":           "{}",
		"debug/build/far/0000000000000002/run/root-output":                             "far",
		"debug/build/sample/0000000000000009/fingerprint/lib-sample":                   "0900000000000000",
		"debug/build/sample/0000000000000009/fingerprint/lib-sample.json":              fmt.Sprintf(needed, 1),
		"debug/build/sample/0000000000000009/out/libsample-0000000000000009.rmeta":     "sample",
	})

	if err := shared.take(lockedCrate(t, "near-lib", "far"), place, name); err != nil {
		t.Fatal(err)
	}

	needs, known, err := shared.needsOf(name)
	if want := []string{"far-0000000000000002", "near-lib-0000000000000001"}; err != nil || !known || !slices.Equal(needs.Units["debug"], want) {
		t.Fatalf("the command needs %v, want %v: %v", needs.Units, want, err)
	}

	next := t.TempDir()
	for range 2 {
		if err := shared.lend(next, needs); err != nil {
			t.Fatal(err)
		}
	}

	if lent, err := NamesOfUnits(filepath.Join(next, "debug")); err != nil || !slices.Equal(lent, needs.Units["debug"]) {
		t.Fatalf("the next test gets %v and %v", lent, err)
	}

	for file, want := range map[string]string{
		"near-lib/0000000000000001/out/libnear_lib-0000000000000001.rmeta": "near",
		"far/0000000000000002/run/root-output":                             "far",
	} {
		if content, err := os.ReadFile(filepath.Join(next, "debug", "build", file)); err != nil || string(content) != want {
			t.Errorf("the next test gets %q in %s: %v", content, file, err)
		}
	}
}

func TestALibraryWhoseFingerprintStandsInAnUnknownPlaceIsAnErrorAndNoEmptyStore(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	place, root := t.TempDir(), lockedCrate(t, "near", "far")
	compileInto(t, place, "debug", compiledUnit{name: "near", number: 1}.lentBy(shared))
	writeBelow(t, place, map[string]string{"debug/build/near-0000000000000001/out/librust_out.rmeta": "written by a build script"})

	if err := shared.take(root, place, needsOf("manifests", "check")); err != nil {
		t.Fatalf("a command that compiled nothing fails: %v", err)
	}

	writeBelow(t, place, map[string]string{
		"debug/units/far/0000000000000002/print":                        "0200000000000000",
		"debug/units/far/0000000000000002/libfar-0000000000000002.rlib": "far",
	})

	const want = "libfar-0000000000000002.rlib, and its fingerprint stands neither in .fingerprint nor in build/NAME/HASH/fingerprint"
	if err := shared.take(root, place, needsOf("manifests", "check")); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("the store gives %v, want %s", err, want)
	}
}

func TestTheStoreStartsEmptyAgainAfterItPassedItsLimit(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()

	reopen := func(limit int64) {
		opened, err := openStore(directory, limit)
		if err != nil {
			t.Fatal(err)
		}

		if err := opened.close(); err != nil {
			t.Fatal(err)
		}
	}

	reopen(100)

	unit := filepath.Join(directory, "units", "a-library")
	if err := os.WriteFile(unit, make([]byte, 100), 0o644); err != nil {
		t.Fatal(err)
	}

	reopen(100)

	if _, err := os.Stat(unit); err != nil {
		t.Fatalf("a store below its limit lost a library: %v", err)
	}

	reopen(99)

	if _, err := os.Stat(unit); !os.IsNotExist(err) {
		t.Fatalf("a store above its limit keeps a library: %v", err)
	}
}

func TestTheFinishedProgramsStandOnTheDiskOfTheStoreAndLiveAsLongAsTheirCrate(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	root, next := filepath.Join(t.TempDir(), "crate"), t.TempDir()
	writeBelow(t, root, map[string]string{"src/lib.rs": library})

	program := filepath.Join(root, "target", "program")

	for _, crate := range []string{root, root, next} {
		if err := shared.finishProgramsOf(crate); err != nil {
			t.Fatal(err)
		}

		if crate == root {
			writeBelow(t, root, map[string]string{"target/program": "built"})
		}
	}

	finished, err := filepath.EvalSymlinks(program)
	if err != nil || filepath.Dir(filepath.Dir(finished)) != shared.directory {
		t.Fatalf("cargo finishes the program as %q, want a place below %q: %v", finished, shared.directory, err)
	}

	if err := errors.Join(os.RemoveAll(root), shared.finishProgramsOf(t.TempDir())); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(finished); !os.IsNotExist(err) {
		t.Errorf("%s stays after its crate is gone: %v", finished, err)
	}

	other := t.TempDir()
	writeBelow(t, other, map[string]string{"target/program": "old"})

	if err := shared.finishProgramsOf(other); err != nil {
		t.Fatalf("a crate that already has finished programs: %v", err)
	}

	if content, err := os.ReadFile(filepath.Join(other, "target", "program")); err != nil || string(content) != "old" {
		t.Errorf("the programs of a crate are gone: %q, %v", content, err)
	}

	lost := t.TempDir()
	if err := os.Symlink(filepath.Join(lost, "missing"), filepath.Join(lost, "target")); err != nil {
		t.Fatal(err)
	}

	if err := shared.finishProgramsOf(lost); err == nil || !strings.Contains(err.Error(), "leads to a missing directory") {
		t.Errorf("a link to a missing directory passes: %v", err)
	}
}

func TestASecondTestUsesAndRebuildsTheProgramThatTheFirstTestBuilt(t *testing.T) {
	t.Parallel()

	root := crateWith(t, "", library)
	writeBelow(t, root, map[string]string{"src/main.rs": "fn main() {\n    println!(\"{}\", sample::answer());\n}\n"})

	run := func(t *testing.T) {
		t.Helper()

		if out, err := exec.Command(filepath.Join(root, "target", "debug", "sample")).CombinedOutput(); err != nil || string(out) != "42\n" {
			t.Fatalf("the program prints %q and ends with %v", out, err)
		}
	}

	for _, name := range []string{"the first test", "the second test"} {
		t.Run(name, func(t *testing.T) {
			if name == "the second test" {
				run(t)
			}

			ShareLibraries(t, root, "build")

			command := exec.Command("cargo", "build")
			command.Dir = root

			if out, err := command.CombinedOutput(); err != nil {
				t.Fatalf("building the program: %v\n%s", err, out)
			}

			run(t)
		})
	}

	run(t)
}

func TestEachCrateGetsABuildDirectoryOfItsOwnThatIsGoneAfterTheTest(t *testing.T) {
	t.Parallel()

	var used []string

	t.Run("two crates", func(t *testing.T) {
		for range 2 {
			root := crateWith(t, "", library)
			ShareLibraries(t, root, "check")

			if out, err := check(t, root); err != nil {
				t.Fatalf("checking the crate: %v\n%s", err, out)
			}

			lock.Lock()
			place := crates[root].place
			lock.Unlock()

			ShareLibraries(t, root, "check")
			ShareLibraries(t, root, "build")

			if crates[root].place != place {
				t.Errorf("the second command of a crate builds in %s, and the first one in %s", crates[root].place, place)
			}

			used = append(used, place)
			KeepLibraries(t, root)

			if hasTurn(t.Name()) {
				t.Error("the test keeps its turn after its libraries are kept")
			}
		}
	})

	if len(used) != 2 || used[0] == used[1] {
		t.Fatalf("the crates build in %v", used)
	}

	for _, place := range used {
		if _, err := os.Stat(place); !os.IsNotExist(err) {
			t.Errorf("%s stays after the test: %v", place, err)
		}
	}
}

func TestLibrariesThatTwoCratesCompiledAtTheSameTimeStillFitTogether(t *testing.T) {
	t.Parallel()

	const (
		traits  = "\n[dependencies]\nserde = \"1\"\n"
		derived = "\n[dependencies]\nserde = { version = \"1\", features = [\"derive\"] }\n"
		usesIt  = "#[derive(Default, serde::Deserialize)]\npub struct Answer {\n    pub number: u32,\n}\n"
	)

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	for _, crate := range [][3]string{{"traits", traits, library}, {"derived", derived, usesIt}} {
		name := crate[0]
		root, place := crateWith(t, crate[1], crate[2]), filepath.Join(shared.directory, "place-of-"+name)
		if err := configure(root, place, ""); err != nil {
			t.Fatal(err)
		}

		if out, err := check(t, root); err != nil {
			t.Fatalf("checking the crate of the %s: %v\n%s", name, err, out)
		}

		defer func() {
			if err := removeWithReadOnlyDirectories(place); err != nil {
				t.Error(err)
			}
		}()

		if err := shared.take(root, place, name); err != nil {
			t.Fatal(err)
		}

		_, known, err := shared.needsOf(name)
		if err != nil {
			t.Fatal(err)
		}

		if !known {
			t.Errorf("a library of the %s depends on the directory it was compiled in, so the store refuses it", name)
		}
	}

	if out, err := checkIn(t, shared, crateWith(t, derived, usesIt)); err != nil {
		t.Fatalf("the kept libraries do not fit together: %v\n%s", err, out)
	}
}

func TestAStoreThatAnotherTestProgramUsesIsNeverEmptiedAndTheDirectoriesOfTheTestsDoNotCount(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()

	used, err := openStore(directory, 100)
	if err != nil {
		t.Fatal(err)
	}

	unit := filepath.Join(directory, "units", "a-library")
	if err := os.WriteFile(unit, make([]byte, 101), 0o644); err != nil {
		t.Fatal(err)
	}

	other, err := openStore(directory, 100)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(unit); err != nil {
		t.Fatalf("the store lost a library that another program uses: %v", err)
	}

	if err := errors.Join(used.close(), other.close(), os.Truncate(unit, 99)); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(directory, "place-1-1"), make([]byte, 100), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := openStore(directory, 100); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(unit); err != nil {
		t.Fatalf("the directory of a test counted for the limit: %v", err)
	}
}

func TestOnlyOneTestCompilesTheLibrariesOfOneManifestAndTheNextOneWaitsForIdleCores(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	idle := true
	shared.idle = func() (bool, error) { return idle, nil }

	first, err := shared.turnFor("one")
	if err != nil || first == nil {
		t.Fatalf("the first test gets no turn: %v", err)
	}

	if second, err := shared.turnFor("one"); err != nil || second != nil {
		t.Fatalf("a second test compiles the same libraries: %v", err)
	}

	idle = false

	if other, err := shared.turnFor("two"); err != nil || other != nil {
		t.Fatalf("a test compiles other libraries while every core works: %v", err)
	}

	idle = true

	other, err := shared.turnFor("two")
	if err != nil || other == nil {
		t.Fatalf("no test compiles other libraries while the cores stay idle: %v", err)
	}

	if err := errors.Join(unlock(first), unlock(other)); err != nil {
		t.Fatal(err)
	}

	if again, err := shared.turnFor("one"); err != nil || again == nil {
		t.Fatalf("an ended turn never comes back: %v", err)
	}
}

func TestATestStopsWaitingOnlyWhenEveryPlaceWaitsForATurnOfTheSameProgram(t *testing.T) {
	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	shared.idle = func() (bool, error) { return true, nil }

	for name, test := range map[string]struct {
		others      int
		isOfAnother bool
		ends        bool
	}{
		"every place waits":                          {parallelTests() - 1, false, true},
		"one place works":                            {parallelTests() - 2, false, false},
		"another program compiles for the same test": {parallelTests() - 1, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			const holder = "a test that ended its function and waits for its subtest"

			turn, err := shared.turnFor(needsOf("manifests", "build"))
			if turn == nil || err != nil {
				t.Fatalf("no turn is free: %v", err)
			}

			lock.Lock()
			waiting += test.others
			if !test.isOfAnother {
				turns[holder] = turn
			}
			lock.Unlock()

			ended := make(chan error, 1)
			go func() {
				_, err := shared.wait(t, "manifests", "build")
				ended <- err
			}()

			hasEnded, longest := false, time.Second
			if test.ends {
				longest = patienceOfATest
			}

			select {
			case err = <-ended:
				hasEnded = true
			case <-time.After(longest):
			}

			if hasEnded != test.ends || err != nil {
				t.Errorf("the test ended its wait: %t, want %t, %v", hasEnded, test.ends, err)
			}

			lock.Lock()
			waiting -= test.others
			delete(turns, holder)
			lock.Unlock()

			if err := unlock(turn); err != nil {
				t.Fatal(err)
			}

			if !hasEnded {
				if err := <-ended; err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestATestThatCompiledNoNewLibraryNeverWaitsForTheStore(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	root, place := crateWith(t, "", library), t.TempDir()
	if err := configure(root, place, ""); err != nil {
		t.Fatal(err)
	}

	if out, err := check(t, root); err != nil {
		t.Fatalf("checking the crate: %v\n%s", err, out)
	}

	if err := shared.take(root, place, "manifests"); err != nil {
		t.Fatal(err)
	}

	ended := make(chan error, 1)

	err = shared.locked(syscall.LOCK_EX, func() error {
		go func() { ended <- shared.take(root, place, "manifests") }()

		select {
		case err := <-ended:
			return err
		case <-time.After(patienceOfATest):
			return errors.New("the test waits for the store")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestACrateThatWasOnlyCheckedIsNotKnownForABuildAndKeepsItsVersions(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	root, place := crateWith(t, "", library), t.TempDir()
	if err := configure(root, place, ""); err != nil {
		t.Fatal(err)
	}

	if out, err := check(t, root); err != nil {
		t.Fatalf("checking the crate: %v\n%s", err, out)
	}

	if err := shared.take(root, place, needsOf("manifests", "check")); err != nil {
		t.Fatal(err)
	}

	if _, known, err := shared.needsOf(needsOf("manifests", "build")); known || err != nil {
		t.Fatalf("a build of a crate that was only checked is known: %v", err)
	}

	needs, err := shared.everything("manifests", "build")
	if err != nil || !strings.Contains(needs.Lock, `name = "sample"`) {
		t.Fatalf("the build gets no versions of the check: %v", err)
	}
}
