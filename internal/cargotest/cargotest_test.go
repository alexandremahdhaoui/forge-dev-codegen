package cargotest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const library = "pub fn answer() -> u32 {\n    42\n}\n"

func crateWith(t *testing.T, source string) string {
	t.Helper()

	root := t.TempDir()
	earlier := time.Now().Add(-time.Hour)

	for file, content := range map[string]string{
		"Cargo.toml": "[workspace]\n\n[package]\nname = \"sample\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"src/lib.rs": source,
	} {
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

	ShareLibraries(t, root)

	cmd := exec.Command("cargo", "check")
	cmd.Dir = root

	out, err := cmd.CombinedOutput()

	return string(out), err
}

func TestAnOlderCopyOfACrateThatSharesTheLibrariesHidesNoError(t *testing.T) {
	t.Parallel()

	good := crateWith(t, library)
	wrong := crateWith(t, strings.Replace(library, "42", `"42"`, 1))

	if out, err := check(t, good); err != nil {
		t.Fatalf("checking the right copy: %v\n%s", err, out)
	}

	if out, err := check(t, wrong); err == nil || !strings.Contains(out, "error[E0308]") {
		t.Fatalf("the wrong copy passes after the right one: %v\n%s", err, out)
	}

	if out, err := check(t, good); err != nil {
		t.Fatalf("checking the right copy again: %v\n%s", err, out)
	}
}

func TestTwoTestsAtTheSameTimeNeverShareOneBuildDirectory(t *testing.T) {
	t.Parallel()

	found := make(chan string, 2)

	t.Run("both", func(t *testing.T) {
		for _, name := range []string{"one", "two"} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				root := t.TempDir()
				ShareLibraries(t, root)

				config, err := os.ReadFile(filepath.Join(root, ".cargo", "config.toml"))
				if err != nil {
					t.Fatal(err)
				}

				line, _, _ := strings.Cut(strings.TrimPrefix(string(config), "[build]\n"), "\n")
				found <- line

				for deadline := time.Now().Add(5 * time.Second); len(found) < 2 && time.Now().Before(deadline); {
					time.Sleep(pause)
				}
			})
		}
	})

	if one, two := <-found, <-found; one == two {
		t.Fatalf("both tests build in %s at the same time", one)
	}
}

func TestTheOldestBuildDirectoriesGoFirstWhenAllOfThemPassTheLimitAndADirectoryInUseStays(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	now := time.Now()

	for name, age := range map[string]time.Duration{"in-use": 4, "oldest": 3, "older": 2, "newest": 1} {
		place := filepath.Join(directory, name)
		if err := os.Mkdir(place, 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(place, "library"), make([]byte, 100), 0o644); err != nil {
			t.Fatal(err)
		}

		used := now.Add(-age * time.Hour)
		if err := os.Chtimes(place, used, used); err != nil {
			t.Fatal(err)
		}

		if name != "in-use" {
			continue
		}

		held, err := lockOf(place)
		if err != nil {
			t.Fatal(err)
		}

		defer func() { _ = unlock(held) }()
	}

	if err := removeOldest(directory, 250); err != nil {
		t.Fatal(err)
	}

	for name, stays := range map[string]bool{"in-use": true, "oldest": false, "older": false, "newest": true} {
		if _, err := os.Stat(filepath.Join(directory, name)); (err == nil) != stays {
			t.Errorf("the directory %s stays: %t, want %t", name, err == nil, stays)
		}
	}
}
