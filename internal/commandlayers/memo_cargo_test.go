// Copyright 2024 Alexandre Mahdhaoui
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

package commandlayers_test

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargotest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layercheck"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/sampletool"
)

func copyOfMemo(t *testing.T) string {
	t.Helper()

	from, root := filepath.Join("..", "..", "demo", "memo"), t.TempDir()

	err := filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		relative, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}

		to := filepath.Join(root, relative)

		switch {
		case relative == "target":
			return filepath.SkipDir
		case entry.IsDir():
			return os.MkdirAll(to, 0o755)
		case entry.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}

			return os.Symlink(link, to)
		}

		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		return os.WriteFile(to, content, 0o644)
	})
	if err != nil {
		t.Fatalf("copying the demo tool: %v", err)
	}

	return root
}

func appendTo(t *testing.T, root, file, text string) {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		t.Fatalf("reading %s: %v", file, err)
	}

	sampletool.WriteFile(t, filepath.Join(root, file), string(content)+text)
}

func layerFailuresOf(t *testing.T, root string) string {
	t.Helper()

	cargotest.ShareLibraries(t, root, "layer-check")

	failures, err := layercheck.Check(context.Background(), root)
	if err != nil {
		t.Fatalf("checking the layers: %v", err)
	}

	text := ""
	for _, failure := range failures {
		text += failure.Run + "\n" + failure.Output + "\n"
	}

	return text
}

func layoutFindingsOf(t *testing.T, root string) string {
	t.Helper()

	findings, err := goldenpath.Check(goldenpath.Options{Layout: goldenpath.LayoutRust, RootDir: root})
	if err != nil {
		t.Fatalf("checking the layout: %v", err)
	}

	text := ""
	for _, finding := range findings {
		text += finding.Rule + " " + finding.Path + " " + finding.Message + "\n"
	}

	return text
}

func TestTheDemoToolPassesTheFourLayerRunsAndTheLayoutCheck(t *testing.T) {
	t.Parallel()

	root := copyOfMemo(t)

	if text := layerFailuresOf(t, root) + layoutFindingsOf(t, root); text != "" {
		t.Fatalf("the demo tool is refused\n%s", text)
	}
}

func TestADriverOfTheDemoToolNeverReachesAnAdapterPort(t *testing.T) {
	t.Parallel()

	for _, port := range []string{"crate::cli::port::show_reads::ShowReads", "crate::cli::port::run::Run", "crate::port::memo_store::MemoStore"} {
		t.Run(port, func(t *testing.T) {
			t.Parallel()

			root := copyOfMemo(t)
			appendTo(t, root, "src/cli/driver/zz_generated_show_driver.rs", "\npub type Planted = dyn "+port+";\n")

			text := layerFailuresOf(t, root)
			t.Log(text)

			for _, want := range []string{"the feature layer-driver\n", "src/cli/driver/zz_generated_show_driver.rs", "configured out"} {
				if !strings.Contains(text, want) {
					t.Errorf("the port %s gives no %q", port, want)
				}
			}

			if strings.Contains(text, "the feature layer-controller") || strings.Contains(text, "the feature layer-adapter") {
				t.Errorf("the port %s fails another run", port)
			}
		})
	}
}

func TestAControllerOfTheDemoToolThatWritesAFileItselfIsRefusedWithTheKindThatDoesTheWork(t *testing.T) {
	t.Parallel()

	const planted = "\npub fn planted() -> std::io::Result<()> {\n    std::fs::write(\"planted\", \"\")\n}\n"

	root := copyOfMemo(t)
	appendTo(t, root, "src/cli/controller/write_controller.rs", planted)

	cargotest.ShareLibraries(t, root, "clippy")

	cmd := exec.Command("cargo", "clippy", "--all-targets", "--", "-D", "warnings")
	cmd.Dir = root

	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)

	if err == nil {
		t.Fatal("clippy accepts the call")
	}

	for _, want := range []string{"use of a disallowed method `std::fs::write`", "a port of the kind writeFile"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("clippy does not print %q", want)
		}
	}
}

func TestAControllerOfTheDemoToolThatComparesASecretWithTheCrateOfTheAdaptersIsRefused(t *testing.T) {
	t.Parallel()

	const planted = "\npub fn planted(a: &[u8], b: &[u8]) -> bool {\n    aws_lc_rs::constant_time::verify_slices_are_equal(a, b).is_ok()\n}\n"

	withCrate := func(dependency, feature string) string {
		root := copyOfMemo(t)
		appendTo(t, root, "src/cli/controller/write_controller.rs", planted)

		manifest, err := os.ReadFile(filepath.Join(root, "Cargo.toml"))
		if err != nil {
			t.Fatalf("reading Cargo.toml: %v", err)
		}

		sampletool.WriteFile(t, filepath.Join(root, "Cargo.toml"), strings.NewReplacer(
			"[dependencies]\n", "[dependencies]\n"+dependency+"\n",
			`layer-adapter = ["layer-port", `, `layer-adapter = ["layer-port", `+feature,
		).Replace(string(manifest)))

		return root
	}

	text := layerFailuresOf(t, withCrate(`aws-lc-rs = { version = "1", optional = true }`, `"dep:aws-lc-rs", `))
	t.Log(text)

	for _, want := range []string{"the feature layer-controller\n", "src/cli/controller/write_controller.rs", "aws_lc_rs"} {
		if !strings.Contains(text, want) {
			t.Errorf("the layer check prints no %q", want)
		}
	}

	const want = `every layer reaches the dependency "aws-lc-rs", set optional = true and list "dep:aws-lc-rs" under the feature of its layer`
	if findings := layoutFindingsOf(t, withCrate(`aws-lc-rs = "1"`, "")); !strings.Contains(findings, want) {
		t.Errorf("the layout check prints no %q\n%s", want, findings)
	}
}

func TestAHandmadeAdapterOfTheDemoToolIsRefused(t *testing.T) {
	t.Parallel()

	const adapter = `use crate::cli::port::failure::ReadError;
use crate::cli::port::show_reads::ShowReads;
use crate::cli::types::run::{FileContent, ReadFile};

pub struct Planted;

impl ShowReads for Planted {
    fn read_file_in_memo_dir(&self, _: ReadFile) -> Result<Option<FileContent>, ReadError> {
        Ok(None)
    }
}
`

	for file, wants := range map[string][]string{
		"src/cli/adapter/planted.rs":             {"rust-hand-written-adapter src/cli/adapter/planted.rs", "rust-file-not-mounted"},
		"src/adapter/planted.rs":                 {"rust-hand-written-adapter src/adapter/planted.rs", "rust-file-not-mounted"},
		"src/cli/controller/show_controller.rs":  {"rust-hand-written-adapter src/cli/controller/show_controller.rs"},
		"src/cli/controller/write_controller.rs": {"rust-hand-written-adapter src/cli/controller/write_controller.rs"},
	} {
		t.Run(file, func(t *testing.T) {
			root := copyOfMemo(t)

			if strings.HasSuffix(file, "planted.rs") {
				sampletool.WriteFile(t, filepath.Join(root, file), adapter)
			} else {
				appendTo(t, root, file, "\n"+adapter)
			}

			text := layoutFindingsOf(t, root)
			t.Log(text)

			for _, want := range wants {
				if !strings.Contains(text, want) {
					t.Errorf("the layout check prints no %q", want)
				}
			}
		})
	}
}
