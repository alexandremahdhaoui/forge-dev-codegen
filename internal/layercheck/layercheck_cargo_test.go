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
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargotest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
)

const (
	packageOfTheCrate = "[workspace]\n\n[package]\nname = \"hello\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"
	adapterOfTheCrate = "pub struct Disk;\n"
	useOfTheAdapter   = "pub fn planted(_: crate::adapter::Disk) {}\n"
)

func crate(t *testing.T, features, controller string) string {
	t.Helper()

	root := t.TempDir()
	t.Setenv("CARGO_TARGET_DIR", filepath.Join(root, "target"))

	for name, content := range map[string]string{
		"Cargo.toml":        packageOfTheCrate + features,
		"src/lib.rs":        rustlayers.Mounts([]string{"adapter", "controller", "driver", "port", "types", "util"}),
		"src/adapter.rs":    adapterOfTheCrate,
		"src/controller.rs": controller,
		"src/driver.rs":     "",
		"src/port.rs":       "",
		"src/types.rs":      "",
		"src/util.rs":       "",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	return root
}

func messagesOf(t *testing.T, file string) []string {
	t.Helper()

	var out strings.Builder
	if err := PrintMessages(context.Background(), file, &out); err != nil {
		t.Fatal(err)
	}

	return strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
}

func TestACrateThatKeepsItsLayersApartPasses(t *testing.T) {
	root := crate(t, rustlayers.CargoFeatures(), "")

	failures, err := Check(context.Background(), root)
	if err != nil || len(failures) != 0 {
		t.Fatalf("a clean crate failed: %v %+v", err, failures)
	}
}

func TestAControllerThatUsesAnAdapterFailsEachRunThatHoldsTheControllerAndNoAdapter(t *testing.T) {
	root := crate(t, rustlayers.CargoFeatures(), useOfTheAdapter)

	failures, err := Check(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}

	if len(failures) != 2 || failures[0].Run != "the feature layer-controller" || failures[1].Run != "the feature layer-driver" {
		t.Fatalf("the wrong runs failed: %+v", failures)
	}

	if !strings.Contains(failures[0].Output, "src/controller.rs:1:") {
		t.Fatalf("the output names no line of the controller:\n%s", failures[0].Output)
	}
}

func TestUtilIsALayerThatKnowsNoOtherLayerAndThatEveryLayerMayUse(t *testing.T) {
	const pureFunction = "pub fn trimmed(text: &str) -> &str {\n    text.trim()\n}\n"

	files := map[string]string{
		"src/adapter.rs":    "pub struct Disk;\n",
		"src/controller.rs": "#[cfg(feature = \"layer-controller\")]\npub struct Rules;\n",
		"src/driver.rs":     "pub struct Server;\n",
		"src/port.rs":       "pub trait Store {}\n",
		"src/types.rs":      "pub struct Note;\n",
	}

	for name, test := range map[string]struct {
		file    string
		content string
		refused bool
	}{
		"util uses a type":           {file: "src/util.rs", content: "pub fn planted(_: crate::types::Note) {}\n", refused: true},
		"util uses a port":           {file: "src/util.rs", content: "pub fn planted(_: &dyn crate::port::Store) {}\n", refused: true},
		"util uses a controller":     {file: "src/util.rs", content: "pub fn planted(_: crate::controller::Rules) {}\n", refused: true},
		"util uses a driver":         {file: "src/util.rs", content: "pub fn planted(_: crate::driver::Server) {}\n", refused: true},
		"util uses an adapter":       {file: "src/util.rs", content: "pub fn planted(_: crate::adapter::Disk) {}\n", refused: true},
		"a type uses util":           {file: "src/types.rs", content: "pub fn used() -> &'static str {\n    crate::util::trimmed(\" a \")\n}\n"},
		"a port uses util":           {file: "src/port.rs", content: "pub fn used() -> &'static str {\n    crate::util::trimmed(\" a \")\n}\n"},
		"a controller uses util":     {file: "src/controller.rs", content: "pub fn used() -> &'static str {\n    crate::util::trimmed(\" a \")\n}\n"},
		"an adapter uses util":       {file: "src/adapter.rs", content: "pub fn used() -> &'static str {\n    crate::util::trimmed(\" a \")\n}\n"},
		"a driver uses util":         {file: "src/driver.rs", content: "pub fn used() -> &'static str {\n    crate::util::trimmed(\" a \")\n}\n"},
		"a type uses a port":         {file: "src/types.rs", content: "pub fn planted(_: &dyn crate::port::Store) {}\n", refused: true},
		"a type uses a controller":   {file: "src/types.rs", content: "pub fn planted(_: crate::controller::Rules) {}\n", refused: true},
		"a controller uses the type": {file: "src/controller.rs", content: "pub fn used(_: crate::types::Note) {}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			root := crate(t, rustlayers.CargoFeatures(), "")

			written := maps.Clone(files)
			written["src/util.rs"] = pureFunction
			written[test.file] = test.content

			for file, content := range written {
				if err := os.WriteFile(filepath.Join(root, file), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			failures, err := Check(context.Background(), root)
			if err != nil {
				t.Fatal(err)
			}

			if !test.refused {
				if len(failures) != 0 {
					t.Fatalf("a right use was refused: %+v", failures)
				}

				return
			}

			if len(failures) == 0 || !strings.Contains(failures[0].Output, test.file+":1:") {
				t.Fatalf("the wrong use passed: %+v", failures)
			}
		})
	}
}

func TestTheEditorReadsAnErrorOfTheLayerCheckOnce(t *testing.T) {
	root := crate(t, rustlayers.CargoFeatures(), useOfTheAdapter)

	messages := messagesOf(t, filepath.Join(root, "src", "controller.rs"))
	if len(messages) != 1 || !strings.Contains(messages[0], `"file_name":"src/controller.rs"`) {
		t.Fatalf("the editor needs one message about the controller, got %q", messages)
	}
}

func TestTheEditorReadsOnlyClippyForACrateWithoutLayers(t *testing.T) {
	root := crate(t, "", "")
	if err := os.WriteFile(filepath.Join(root, "src", "lib.rs"), []byte("pub fn planted() {\n    return;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, message := range messagesOf(t, filepath.Join(root, "src", "lib.rs")) {
		if !strings.Contains(message, "clippy::needless_return") {
			t.Fatalf("the editor needs the warning of clippy, got %s", message)
		}
	}

	if _, err := Check(context.Background(), root); err == nil || !strings.Contains(err.Error(), "names no feature layer-port") {
		t.Fatalf("the stage must refuse a crate without layers, got %v", err)
	}
}

func TestABrokenManifestIsAnErrorAndNeverAnEmptyAnswer(t *testing.T) {
	root := crate(t, "[dependencies]\nhello-missing = { path = \"missing\" }\n", "")

	err := PrintMessages(context.Background(), filepath.Join(root, "src", "lib.rs"), &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "hello-missing") {
		t.Fatalf("the reason of cargo is lost: %v", err)
	}
}
