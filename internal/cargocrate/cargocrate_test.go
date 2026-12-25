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

package cargocrate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func manifest(t *testing.T, content string) string {
	t.Helper()

	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}

	for name, text := range map[string]string{"Cargo.toml": content, "src/lib.rs": ""} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	return root
}

func TestAWorkspaceWithoutAPackageIsNoPackageAndHasNoLayers(t *testing.T) {
	crate, err := Read(context.Background(), manifest(t, "[workspace]\n"))
	if err != nil || crate.IsPackage() || crate.HasLayers() {
		t.Fatalf("got %+v, %v", crate, err)
	}
}

func TestAPackageAnswersItsLayersAndItsTargetDirectory(t *testing.T) {
	root := manifest(t, "[workspace]\n\n[package]\nname = \"hello\"\n\n[features]\nlayer-port=[]\n")
	t.Setenv("CARGO_TARGET_DIR", filepath.Join(root, "target"))

	crate, err := Read(context.Background(), root)
	if err != nil || !crate.IsPackage() || !crate.HasLayers() || crate.BuildDirectory != filepath.Join(root, "target") {
		t.Fatalf("got %+v, %v", crate, err)
	}
}

func TestAPackageAnswersTheBuildDirectoryOfItsSettingsAndNotItsTargetDirectory(t *testing.T) {
	root := manifest(t, "[workspace]\n\n[package]\nname = \"hello\"\n")
	t.Setenv("CARGO_TARGET_DIR", filepath.Join(root, "target"))
	t.Setenv("CARGO_BUILD_BUILD_DIR", filepath.Join(root, "build"))

	crate, err := Read(context.Background(), root)
	if err != nil || crate.BuildDirectory != filepath.Join(root, "build") {
		t.Fatalf("got %+v, %v", crate, err)
	}
}

func TestABrokenManifestIsAnErrorWithTheReasonOfCargo(t *testing.T) {
	if _, err := Read(context.Background(), manifest(t, "[package\n")); err == nil || !strings.Contains(err.Error(), "exit status 101: error:") {
		t.Fatalf("the reason of cargo is lost: %v", err)
	}
}
