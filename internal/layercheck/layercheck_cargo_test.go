package layercheck

import (
	"context"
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
		"src/lib.rs":        rustlayers.Mounts([]string{"adapter", "controller", "driver", "port", "types"}),
		"src/adapter.rs":    adapterOfTheCrate,
		"src/controller.rs": controller,
		"src/driver.rs":     "",
		"src/port.rs":       "",
		"src/types.rs":      "",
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
