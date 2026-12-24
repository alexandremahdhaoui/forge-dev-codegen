package cargotest

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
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

	needs, known, err := shared.needsOf("manifests")
	if !known && err == nil {
		needs, err = shared.everything("manifests")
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

	if err := shared.take(root, place, "manifests"); err != nil {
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

func TestTheUnitOfAFailedCompilerRunIsNeverKept(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	place := t.TempDir()
	for file, content := range map[string]string{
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
	} {
		path := filepath.Join(place, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	root := t.TempDir()
	lines := "[[package]]\nname = \"good\"\nsource = \"registry\"\n\n[[package]]\nname = \"sample\"\nversion = \"0.1.0\"\n"

	if err := os.WriteFile(filepath.Join(root, "Cargo.lock"), []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := shared.take(root, place, "manifests"); err != nil {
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

		fingerprints, err := fingerprintsBelow(place)
		if err != nil {
			t.Fatal(err)
		}

		complete, err := shared.isComplete(fingerprints, map[string]bool{"sample": true}, name)
		if err != nil {
			t.Fatal(err)
		}

		if !complete {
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
	shared.idle = func(time.Duration) (bool, error) { return idle, nil }

	first, err := shared.turnFor("one", time.Second)
	if err != nil || first == nil {
		t.Fatalf("the first test gets no turn: %v", err)
	}

	if second, err := shared.turnFor("one", 0); err != nil || second != nil {
		t.Fatalf("a second test compiles the same libraries: %v", err)
	}

	idle = false

	if other, err := shared.turnFor("two", 0); err != nil || other != nil {
		t.Fatalf("a test compiles other libraries while every core works: %v", err)
	}

	idle = true

	other, err := shared.turnFor("two", time.Second)
	if err != nil || other == nil {
		t.Fatalf("no test compiles other libraries while the cores stay idle: %v", err)
	}

	if err := errors.Join(unlock(first), unlock(other)); err != nil {
		t.Fatal(err)
	}

	if again, err := shared.turnFor("one", time.Second); err != nil || again == nil {
		t.Fatalf("an ended turn never comes back: %v", err)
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
		case <-time.After(20 * time.Second):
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

	needs, err := shared.everything("manifests")
	if err != nil || !strings.Contains(needs.Lock, `name = "sample"`) {
		t.Fatalf("the build gets no versions of the check: %v", err)
	}
}

func TestATestWaitsForNoOtherTestWhenTheStoreHoldsItsLibrariesForTheSameCommand(t *testing.T) {
	t.Parallel()

	shared, err := openStore(t.TempDir(), limit)
	if err != nil {
		t.Fatal(err)
	}

	needs := filepath.Join(shared.directory, "needs", needsOf("first", "layer-check"))
	if err := os.WriteFile(needs, []byte(`{"Libraries": ["serde", "serde_json", "rand_core"]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		manifest, command string
		want              bool
	}{
		{"[package]\nname = \"sample\"\n", "check", true},
		{"[dependencies]\nserde = \"1\"\n\n[dev-dependencies]\nserde_json.workspace = true\n", "layer-check", true},
		{"[dependencies]\nserde = \"1\"\ntokio = { version = \"1\" }\n", "layer-check", false},
		{"[target.'cfg(unix)'.dependencies]\nrustix = \"1\"\n", "layer-check", false},
		{"[dependencies.tokio]\nversion = \"1\"\n", "layer-check", false},
		{"[dependencies]\nserde = \"1\"\n", "check", false},
	} {
		got, err := shared.holdsLibraries(dependenciesOf(test.manifest), test.command)
		if err != nil {
			t.Fatal(err)
		}

		if got != test.want {
			t.Errorf("the store holds the libraries for %s: %t, want %t\n%s", test.command, got, test.want, test.manifest)
		}
	}
}
