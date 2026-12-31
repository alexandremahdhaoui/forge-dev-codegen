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

package layercheck

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargotest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
)

const (
	testModuleWithTheNameOfTheAdapters = `use crate::*;

#[cfg(test)]
mod adapter {
    pub struct Disk;
}

pub fn planted(_: adapter::Disk) {}
`
	testMacroInFrontOfThePathToAnAdapter = `macro_rules! planted {
    () => {
        crate::adapter::Disk
    };
}

#[cfg(test)]
macro_rules! planted {
    () => {
        ()
    };
}

pub fn used(_: planted!()) {}
`
)

func cargoThatEndsWith(t *testing.T, ending string) {
	t.Helper()

	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Fatal(err)
	}

	bin := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = metadata ]; then exec %q \"$@\"; fi\n%s\n", cargo, ending)

	if err := os.WriteFile(filepath.Join(bin, "cargo"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestACargoThatFailsWithoutAWordIsAFailureThatNamesHowCargoEnded(t *testing.T) {
	for ending, want := range map[string]string{
		"exit 101":   "exit status 101",
		"kill -9 $$": "signal: killed",
	} {
		t.Run(want, func(t *testing.T) {
			root := crate(t, rustlayers.CargoFeatures(), "")
			cargoThatEndsWith(t, ending)

			failures, err := Check(context.Background(), root)
			if err != nil {
				t.Fatal(err)
			}

			if len(failures) != CountOfRuns {
				t.Fatalf("every run must fail, got %+v", failures)
			}

			for _, failure := range failures {
				if !strings.Contains(failure.Output, want) {
					t.Errorf("the failure of %s must name %q, got %q", failure.Run, want, failure.Output)
				}
			}

			if err := PrintMessages(context.Background(), filepath.Join(root, "src", "lib.rs"), &strings.Builder{}); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("the editor must read %q, got %v", want, err)
			}
		})
	}
}

func TestASignalThatStopsCargoIsAnErrorAlsoAfterAPrintedMessage(t *testing.T) {
	root := crate(t, rustlayers.CargoFeatures(), "")
	cargoThatEndsWith(t, `echo '{"reason":"compiler-message","message":{"level":"error","message":"planted"}}'`+"\nkill -9 $$")

	if err := PrintMessages(context.Background(), filepath.Join(root, "src", "lib.rs"), &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "signal: killed") {
		t.Fatalf("the signal is lost: %v", err)
	}
}

func TestTestCodeHidesNoUseOfAnAdapter(t *testing.T) {
	for name, controller := range map[string]string{
		"a module of the tests": testModuleWithTheNameOfTheAdapters,
		"a macro of the tests":  testMacroInFrontOfThePathToAnAdapter,
	} {
		t.Run(name, func(t *testing.T) {
			root := crate(t, rustlayers.CargoFeatures(), controller)

			failures, err := Check(context.Background(), root)
			if err != nil {
				t.Fatal(err)
			}

			if len(failures) == 0 || !strings.Contains(failures[0].Run, "the feature layer-controller") || !strings.Contains(failures[0].Output, "src/controller.rs") {
				t.Fatalf("the use of the adapter passed: %+v", failures)
			}

			if messages := messagesOf(t, filepath.Join(root, "src", "controller.rs")); !strings.Contains(strings.Join(messages, "\n"), `"level":"error"`) {
				t.Fatalf("the editor shows no error: %q", messages)
			}
		})
	}
}

func TestAWarningNeverHidesTheReasonWhyCargoFailed(t *testing.T) {
	root := crate(t, "", "")

	for name, content := range map[string]string{
		"src/lib.rs": "",
		"build.rs":   "fn unused() {}\n\nfn main() {\n    panic!(\"the build script fails\");\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	err := PrintMessages(context.Background(), filepath.Join(root, "src", "lib.rs"), &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "the build script fails") {
		t.Fatalf("the reason of cargo is lost: %v", err)
	}
}

func TestALintNeverFailsARunThatHoldsOnlyAPartOfTheCrate(t *testing.T) {
	root := crate(t, rustlayers.CargoFeatures()+"\n[lints.rust]\nwarnings = \"deny\"\ndead_code = \"deny\"\nunused_imports = \"deny\"\n", "")

	for name, content := range map[string]string{
		"src/types.rs":   "mod width {\n    pub(crate) fn of_a_line() -> u16 {\n        80\n    }\n}\n\npub(crate) use width::of_a_line;\n",
		"src/adapter.rs": "pub fn width() -> u16 {\n    crate::types::of_a_line()\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	failures, err := Check(context.Background(), root)
	if err != nil || len(failures) != 0 {
		t.Fatalf("valid code failed: %v %+v", err, failures)
	}

	if messages := messagesOf(t, filepath.Join(root, "src", "types.rs")); messages[0] != "" {
		t.Fatalf("the editor shows a message for valid code: %q", messages)
	}
}

func TestAForbiddenUseFailsAlsoBesideADeniedLint(t *testing.T) {
	root := crate(t, rustlayers.CargoFeatures()+"\n[lints.rust]\ndead_code = \"deny\"\n", useOfTheAdapter+"\nfn unused() {}\n")

	failures, err := Check(context.Background(), root)
	if err != nil || len(failures) == 0 || !strings.Contains(failures[0].Output, "src/controller.rs:1:") {
		t.Fatalf("the use of the adapter passed: %v %+v", err, failures)
	}
}

func TestTheFeaturesAreReadAsTOMLAndNotAsText(t *testing.T) {
	const spaced = " = "

	features := rustlayers.CargoFeatures()
	if !strings.Contains(features, spaced) {
		t.Fatalf("the features hold no %q, so this test changes nothing\n%s", spaced, features)
	}

	root := crate(t, strings.ReplaceAll(features, spaced, "="), useOfTheAdapter)

	failures, err := Check(context.Background(), root)
	if err != nil || len(failures) == 0 {
		t.Fatalf("the layers of the crate are not found: %v %+v", err, failures)
	}

	if messages := messagesOf(t, filepath.Join(root, "src", "controller.rs")); !strings.Contains(messages[0], `"file_name":"src/controller.rs"`) {
		t.Fatalf("the editor shows no error of the layers: %q", messages)
	}
}

func TestTwoCopiesOfOneCrateThatShareATargetDirectoryHideNoError(t *testing.T) {
	planted := crate(t, rustlayers.CargoFeatures(), useOfTheAdapter)
	clean := crate(t, rustlayers.CargoFeatures(), "")

	if failures, err := Check(context.Background(), clean); err != nil || len(failures) != 0 {
		t.Fatalf("the clean copy failed: %v %+v", err, failures)
	}

	if failures, err := Check(context.Background(), planted); err != nil || len(failures) == 0 {
		t.Fatalf("the planted copy passed: %v %+v", err, failures)
	}
}

func TestTwoCopiesOfOneCrateThatShareATargetDirectoryCompileTheirLibrariesOnce(t *testing.T) {
	library := t.TempDir()
	for name, content := range map[string]string{
		"Cargo.toml": strings.Replace(packageOfTheCrate, "hello", "shelf", 1),
		"src/lib.rs": "pub struct Shelf;\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(library, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(library, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	features := fmt.Sprintf("\n[dependencies]\nshelf = { path = %q }\n", library) + rustlayers.CargoFeatures()
	copies := []string{
		crate(t, features, "pub fn first(_: shelf::Shelf) {}\n"),
		crate(t, features, "pub fn second(_: shelf::Shelf) {}\n"),
	}
	target := os.Getenv("CARGO_TARGET_DIR")

	for _, root := range copies {
		if failures, err := Check(context.Background(), root); err != nil || len(failures) != 0 {
			t.Fatalf("a clean copy failed: %v %+v", err, failures)
		}
	}

	for _, run := range []string{"layer-util", "layer-types", "layer-controller", "layer-adapter", "layer-driver"} {
		names, err := cargotest.NamesOfUnits(filepath.Join(target, "layer-check", run, "debug"))
		if err != nil {
			t.Fatal(err)
		}

		compiled := map[string]int{}
		for _, name := range names {
			library, _, _ := strings.Cut(name, "-")
			compiled[library]++
		}

		if compiled["shelf"] != 1 {
			t.Errorf("the run %s compiled the library %d times, want once: %v", run, compiled["shelf"], names)
		}

		if compiled["hello"] != 4 {
			t.Errorf("the run %s keeps %d places for two copies in two forms, want 4: %v", run, compiled["hello"], names)
		}
	}
}

func TestTwoCopiesOfOneBuildScriptThatShareATargetDirectoryHideNoError(t *testing.T) {
	planted := crate(t, rustlayers.CargoFeatures(), "")
	clean := crate(t, rustlayers.CargoFeatures(), "")

	for root, script := range map[string]string{planted: "fn main() {\n    planted\n}\n", clean: "fn main() {}\n"} {
		if err := os.WriteFile(filepath.Join(root, "build.rs"), []byte(script), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if failures, err := Check(context.Background(), clean); err != nil || len(failures) != 0 {
		t.Fatalf("the clean copy failed: %v %+v", err, failures)
	}

	if failures, err := Check(context.Background(), planted); err != nil || len(failures) == 0 {
		t.Fatalf("the planted copy passed: %v %+v", err, failures)
	}
}

func TestTheTargetDirectoryExistsBeforeTheRunsOfTheEditorStartTogether(t *testing.T) {
	root := crate(t, rustlayers.CargoFeatures(), "")
	cargoThatEndsWith(t, `test -d "$CARGO_TARGET_DIR" || { echo "one cargo replaces the directory of another cargo" >&2; exit 101; }`)

	if err := PrintMessages(context.Background(), filepath.Join(root, "src", "lib.rs"), &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
}
