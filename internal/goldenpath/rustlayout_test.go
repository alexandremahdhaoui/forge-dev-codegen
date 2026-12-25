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

package goldenpath_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
)

const (
	restDriver  = "src/driver/rest/mod.rs"
	restWire    = "src/driver/rest/zz_generated_wire.rs"
	trayMenu    = "src/driver/tray/menu.rs"
	readFile    = "src/adapter/clipboard_system/read.rs"
	adapterMod  = "src/adapter/mod.rs"
	utilFile    = "src/util/line_ends.rs"
	planted     = "pub struct Planted;\n"
	generatedBy = generatedHeader + "\n" + planted
)

func write(t *testing.T, root, file, content string) {
	t.Helper()

	path := filepath.Join(root, file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAFileOrADirectoryInAWrongPlaceIsRefusedWithTheRightPlace(t *testing.T) {
	const layers = "adapter, bin, config, controller, driver, port, types and util"

	tests := []struct {
		name  string
		files map[string]string
		want  goldenpath.Finding
	}{
		{
			name:  "commands directly below src",
			files: map[string]string{"src/cli/mod.rs": generatedBy, "src/cli/forge-dev.yaml": "name: hello-cli\n"},
			want:  goldenpath.Finding{Rule: "rust-src-layout", Path: "src/cli", Message: "src/cli is not a directory of the layout, move its files to src/driver/cli"},
		},
		{
			name:  "a server directly below src",
			files: map[string]string{"src/rest/driver/mod.rs": generatedBy},
			want:  goldenpath.Finding{Rule: "rust-src-layout", Path: "src/rest", Message: "src/rest is not a directory of the layout, move its files to src/driver/rest"},
		},
		{
			name:  "the directory src/core",
			files: map[string]string{"src/core/greeting_controller.rs": planted},
			want:  goldenpath.Finding{Rule: "rust-src-layout", Path: "src/core", Message: "src/core is not a directory of the layout, move each file to its layer, src holds only " + layers},
		},
		{
			name:  "a client cell directly below src",
			files: map[string]string{"src/session_client/forge-dev.yaml": "name: hello\n"},
			want:  goldenpath.Finding{Rule: "rust-src-layout", Path: "src/session_client", Message: "src/session_client is not a directory of the layout, move a server to src/driver/PROTOCOL and a client to src/adapter/NAME"},
		},
		{
			name:  "a controller inside a driver",
			files: map[string]string{"src/driver/cli/controller/greet_controller.rs": planted},
			want:  goldenpath.Finding{Rule: "rust-src-layout", Path: "src/driver/cli/controller", Message: "src/driver/cli/controller is not a directory of the layout, move its files to src/controller"},
		},
		{
			name:  "a port inside a driver",
			files: map[string]string{"src/driver/cli/port/store.rs": planted},
			want:  goldenpath.Finding{Rule: "rust-src-layout", Path: "src/driver/cli/port", Message: "src/driver/cli/port is not a directory of the layout, move its files to src/port"},
		},
		{
			name:  "an adapter inside a driver",
			files: map[string]string{"src/driver/cli/adapter/disk.rs": planted},
			want:  goldenpath.Finding{Rule: "rust-src-layout", Path: "src/driver/cli/adapter", Message: "src/driver/cli/adapter is not a directory of the layout, move its files to src/adapter"},
		},
		{
			name:  "types inside a driver",
			files: map[string]string{"src/driver/cli/types/line.rs": planted},
			want:  goldenpath.Finding{Rule: "rust-src-layout", Path: "src/driver/cli/types", Message: "src/driver/cli/types is not a directory of the layout, move its files to src/types"},
		},
		{
			name:  "a directory inside a layer",
			files: map[string]string{"src/controller/greeting/mod.rs": planted},
			want:  goldenpath.Finding{Rule: "rust-src-layout", Path: "src/controller/greeting", Message: "src/controller/greeting is not a directory of the layout, move its files to src/controller"},
		},
		{
			name:  "a file beside the crate root",
			files: map[string]string{"src/helpers.rs": planted},
			want:  goldenpath.Finding{Rule: "rust-src-layout", Path: "src/helpers.rs", Message: "src/helpers.rs stands beside lib.rs, move its code to its layer, src holds only " + layers},
		},
		{
			name:  "a main beside the crate root",
			files: map[string]string{"src/main.rs": "fn main() {}\n"},
			want:  goldenpath.Finding{Rule: "rust-src-layout", Path: "src/main.rs", Message: "src/main.rs stands beside lib.rs, move the file to src/bin"},
		},
		{
			name:  "a driver without its own directory",
			files: map[string]string{"src/driver/tray_driver.rs": planted},
			want:  goldenpath.Finding{Rule: "rust-src-layout", Path: "src/driver/tray_driver.rs", Message: "src/driver/tray_driver.rs has no directory of its own, move the file to src/driver/NAME"},
		},
		{
			name:  "a cell that fills a layer",
			files: map[string]string{"src/controller/forge-dev.yaml": "name: hello\n"},
			want:  goldenpath.Finding{Rule: "rust-src-layout", Path: "src/controller/forge-dev.yaml", Message: "src/controller is no place for a cell, move a server to src/driver/PROTOCOL and a client to src/adapter/NAME"},
		},
		{
			name:  "a second controllers.yaml",
			files: map[string]string{"src/controller/controllers.yaml": "controllers: {}\n"},
			want:  goldenpath.Finding{Rule: "rust-spec-place", Path: "src/controller/controllers.yaml", Message: "src/controller/controllers.yaml is in the wrong place, move the file to controllers.yaml beside Cargo.toml"},
		},
		{
			name:  "a cli.yaml beside Cargo.toml",
			files: map[string]string{"cli.yaml": "commands: {}\n"},
			want:  goldenpath.Finding{Rule: "rust-spec-place", Path: "cli.yaml", Message: "cli.yaml is in the wrong place, move the file to src/driver/cli/cli.yaml"},
		},
		{
			name:  "an lsp.yaml in another driver",
			files: map[string]string{"src/driver/cli/lsp.yaml": "documents: {}\n"},
			want:  goldenpath.Finding{Rule: "rust-spec-place", Path: "src/driver/cli/lsp.yaml", Message: "src/driver/cli/lsp.yaml is in the wrong place, move the file to src/driver/lsp/lsp.yaml"},
		},
		{
			name:  "a cases.yaml in the directory of the tests",
			files: map[string]string{"tests/cases.yaml": "{}\n"},
			want:  goldenpath.Finding{Rule: "rust-spec-place", Path: "tests/cases.yaml", Message: "tests/cases.yaml is in the wrong place, move the file to e2e/cases.yaml"},
		},
		{
			name:  "a text file in a directory of concrete functions",
			files: map[string]string{"src/adapter/clipboard_system/notes.txt": "note\n"},
			want:  goldenpath.Finding{Rule: "rust-layer-stray-file", Path: "src/adapter/clipboard_system/notes.txt", Message: "src/adapter/clipboard_system holds only Rust files, move notes.txt to another place"},
		},
		{
			name:  "an adapter that a person wrote completely",
			files: map[string]string{"src/adapter/disk/mod.rs": planted, "src/adapter/disk/adapter.rs": planted},
			want:  goldenpath.Finding{Rule: "rust-layer-mod-rs", Path: "src/adapter/disk/mod.rs", Message: "src/adapter/disk has no generated mod.rs, so no generator knows its files"},
		},
		{
			name:  "a hand written file in a generated client",
			files: map[string]string{"src/adapter/identity_client/retry.rs": planted},
			want:  goldenpath.Finding{Rule: "rust-hand-written-adapter", Path: "src/adapter/identity_client/retry.rs", Message: "no generator wrote this file, an adapter comes from a generator of forge-dev-codegen, declare a port of the kind runConcreteFunctions in controllers.yaml and write only its functions in src/adapter/NAME"},
		},
		{
			name:  "a helper file that mod.rs does not name",
			files: map[string]string{"src/adapter/clipboard_system/late.rs": planted},
			want:  goldenpath.Finding{Rule: "rust-file-not-mounted", Path: "src/adapter/clipboard_system/late.rs", Message: "no mod line in src/adapter/clipboard_system/mod.rs reaches this file, run forge build --force"},
		},
		{
			name:  "a pure function that mod.rs does not name",
			files: map[string]string{"src/util/late.rs": planted},
			want:  goldenpath.Finding{Rule: "rust-file-not-mounted", Path: "src/util/late.rs", Message: "no mod line in src/util/mod.rs reaches this file, run forge build --force"},
		},
		{
			name:  "a driver that no mod line reaches",
			files: map[string]string{"src/driver/pad/mod.rs": planted},
			want:  goldenpath.Finding{Rule: "rust-file-not-mounted", Path: "src/driver/pad", Message: "no mod line in src/driver/mod.rs reaches this directory, run forge build --force"},
		},
		{
			name: "a client cell below the drivers",
			files: map[string]string{
				"src/driver/rest/zz_generated_cell.yaml": "provides:\n  adapters:\n    - name: identity\n",
			},
			want: goldenpath.Finding{Rule: "rust-cell-place", Path: "src/driver/rest", Message: "the cell provides an adapter, move a generated client to src/adapter/NAME"},
		},
		{
			name: "a server cell below the adapters",
			files: map[string]string{
				"src/adapter/identity_client/zz_generated_cell.yaml": "provides:\n  drivers:\n    - name: http\n",
			},
			want: goldenpath.Finding{Rule: "rust-cell-place", Path: "src/adapter/identity_client", Message: "the cell provides a driver, move a server to src/driver/PROTOCOL"},
		},
		{
			name: "a driver cell that brings its own port",
			files: map[string]string{
				"src/driver/rest/zz_generated_cell.yaml": "provides:\n  ports:\n    - trait: GreetingStore\n",
			},
			want: goldenpath.Finding{Rule: "rust-cell-place", Path: "src/driver/rest", Message: "the cell provides a port, declare the port in controllers.yaml beside Cargo.toml"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			root := copyOfTheCleanCrate(t)
			for file, content := range test.files {
				write(t, root, file, content)
			}

			if findings := check(t, goldenpath.LayoutRust, root); !slices.Contains(findings, test.want) {
				t.Fatalf("no finding is %+v, got %+v", test.want, findings)
			}
		})
	}
}

func TestACellWithoutItsManifestIsRefused(t *testing.T) {
	root := copyOfTheCleanCrate(t)
	if err := os.Remove(filepath.Join(root, "src/driver/rest/zz_generated_cell.yaml")); err != nil {
		t.Fatal(err)
	}

	if _, ok := findingFor(check(t, goldenpath.LayoutRust, root), "rust-cell-manifest", "src/driver/rest/zz_generated_cell.yaml"); !ok {
		t.Fatal("the missing manifest passed")
	}
}

func TestASpecFileOfAnotherProjectOrOfABuildDirectoryIsNotRead(t *testing.T) {
	root := copyOfTheCleanCrate(t)

	for _, file := range []string{
		"target/CACHEDIR.TAG", "target/debug/cli.yaml", ".forge/spec-cache/controllers.yaml",
		"tests/fixtures/greeter/Cargo.toml", "tests/fixtures/greeter/src/driver/cli/cli.yaml",
	} {
		write(t, root, file, "")
	}

	if findings := check(t, goldenpath.LayoutRust, root); len(findings) != 0 {
		t.Fatalf("a file outside of the project was refused: %+v", findings)
	}
}

func TestALayerNamesOnlyWhatItMayUse(t *testing.T) {
	const (
		otherDriver  = `, a driver uses no other driver, move shared code to a controller or to src/util and write a path to an own file as crate::driver::`
		otherAdapter = `, an adapter uses no other adapter, move shared code to src/util and write a path to an own file as crate::adapter::clipboard_system or super`
		usesLayer    = `, a function in src/util uses no layer, pass the value as a parameter or move the function to a controller`
	)

	tests := []struct {
		name    string
		file    string
		change  func(string) string
		rule    string
		message string
	}{
		{
			name:    "a driver that names another driver",
			file:    restWire,
			change:  adding("fn planted(_: crate::driver::cli::GreetDriver) {}"),
			rule:    "rust-driver-uses-driver",
			message: `line 15 names "driver"` + otherDriver + "rest or super",
		},
		{
			name:    "a driver that names another driver through super",
			file:    restDriver,
			change:  adding("use super::cli::GreetDriver;"),
			rule:    "rust-driver-uses-driver",
			message: `line 36 names "super"` + otherDriver + "rest or super",
		},
		{
			name:    "a file of a driver that leaves its directory through super",
			file:    trayMenu,
			change:  adding("use super::super::cli::GreetDriver;"),
			rule:    "rust-driver-uses-driver",
			message: `line 3 names "super::super"` + otherDriver + "tray or super",
		},
		{
			name:    "a module inside a driver that leaves the directory through super",
			file:    restDriver,
			change:  adding("mod inner {\n    use super::super::cli::GreetDriver;\n}"),
			rule:    "rust-driver-uses-driver",
			message: `line 37 names "super::super"` + otherDriver + "rest or super",
		},
		{
			name:    "a driver that gives the drivers a second name",
			file:    trayMenu,
			change:  adding("use crate::driver as quiet;"),
			rule:    "rust-driver-uses-driver",
			message: `line 3 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "a driver that imports the drivers by their short name",
			file:    trayMenu,
			change:  adding("use crate::*;\nuse driver as quiet;"),
			rule:    "rust-driver-uses-driver",
			message: `line 4 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "a driver that imports the drivers by their raw short name inside a function",
			file:    trayMenu,
			change:  adding("use crate::*;\nfn planted() {\n    use r#driver as quiet;\n}"),
			rule:    "rust-driver-uses-driver",
			message: `line 5 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "a driver that imports another driver in a group",
			file:    trayMenu,
			change:  adding("use crate::{driver::cli::GreetDriver, types};"),
			rule:    "rust-driver-uses-driver",
			message: `line 3 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "a driver that leaves its directory inside a group",
			file:    trayMenu,
			change:  adding("use super::{super::cli::GreetDriver, TrayDriver};"),
			rule:    "rust-driver-uses-driver",
			message: `line 3 names "super"` + otherDriver + "tray or super",
		},
		{
			name:    "a driver that hands the word driver to a macro of the crate",
			file:    trayMenu,
			change:  adding("macro_rules! path_to {\n    ($layer:ident) => {\n        crate::$layer::cli::GreetDriver\n    };\n}\nfn planted(_: path_to!(driver)) {}"),
			rule:    "rust-driver-uses-driver",
			message: `line 8 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "test code of a driver that names another driver",
			file:    trayMenu,
			change:  adding("#[cfg(test)]\nmod tests {\n    use crate::driver::cli::GreetDriver;\n}"),
			rule:    "rust-driver-uses-driver",
			message: `line 5 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "a driver of the program beside the driver of a crate",
			file:    trayMenu,
			change:  adding("use rust_lsp_common::driver::LspDriver;\nuse crate::driver::cli::GreetDriver;"),
			rule:    "rust-driver-uses-driver",
			message: `line 4 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "the program under the name of a crate",
			file:    trayMenu,
			change:  adding("use crate as rust_lsp_common;\nuse rust_lsp_common::driver::cli::GreetDriver;"),
			rule:    "rust-driver-uses-driver",
			message: `line 4 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "a module under the name of a crate",
			file:    trayMenu,
			change:  adding("mod rust_lsp_common {\n    pub use crate::*;\n}\nfn planted(_: rust_lsp_common::driver::cli::GreetDriver) {}"),
			rule:    "rust-driver-uses-driver",
			message: `line 6 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "a module under the name of a crate behind self",
			file:    trayMenu,
			change:  adding("mod rust_lsp_common {\n    pub use crate::*;\n}\nuse self::rust_lsp_common::driver::cli::GreetDriver;"),
			rule:    "rust-driver-uses-driver",
			message: `line 6 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "the name of a crate below another path in a group",
			file:    trayMenu,
			change:  adding("use crate::{rust_lsp_common::driver::cli::GreetDriver};"),
			rule:    "rust-driver-uses-driver",
			message: `line 3 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "a macro that gives the program a second name",
			file:    trayMenu,
			change:  adding("macro_rules! rename {\n    ($name:ident) => {\n        use crate as $name;\n    };\n}\nrename!(rust_lsp_common);\nuse rust_lsp_common::driver::cli::GreetDriver;"),
			rule:    "rust-driver-uses-driver",
			message: `line 9 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "a macro that receives the name of a crate",
			file:    trayMenu,
			change:  adding("macro_rules! turn {\n    ($name:ident $word:tt) => {\n        use crate $word $name;\n    };\n}\nturn!(rust_lsp_common as);\nuse rust_lsp_common::driver::cli::GreetDriver;"),
			rule:    "rust-driver-uses-driver",
			message: `line 9 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "the driver of a crate that Cargo.toml does not list",
			file:    trayMenu,
			change:  adding("use other_crate::driver::OtherDriver;"),
			rule:    "rust-driver-uses-driver",
			message: `line 3 names "driver"` + otherDriver + "tray or super",
		},
		{
			name:    "a second path to a driver",
			file:    "src/driver/mod.rs",
			change:  adding("pub use cli::GreetDriver;"),
			rule:    "rust-module-root",
			message: "line 8 gives a layer a second path, this file holds only mod lines",
		},
		{
			name:    "a concrete function that names another adapter",
			file:    readFile,
			change:  adding("use crate::adapter::identity_client::IdentityGrpcClient;"),
			rule:    "rust-adapter-uses-adapter",
			message: `line 14 names "adapter"` + otherAdapter,
		},
		{
			name:    "a concrete function that names another adapter through super",
			file:    readFile,
			change:  adding("use super::super::identity_client::IdentityGrpcClient;"),
			rule:    "rust-adapter-uses-adapter",
			message: `line 14 names "super::super"` + otherAdapter,
		},
		{
			name:    "a pure function that names a type",
			file:    utilFile,
			change:  adding("pub fn planted(_: crate::types::greeting::Greeting) {}"),
			rule:    "rust-util-not-pure",
			message: `line 15 names "crate::types"` + usesLayer,
		},
		{
			name:    "a pure function that names a controller through super",
			file:    utilFile,
			change:  adding("use super::super::controller::GreetingController;"),
			rule:    "rust-util-not-pure",
			message: `line 15 names "super::super"` + usesLayer,
		},
		{
			name:    "a pure function that imports layers in a group",
			file:    utilFile,
			change:  adding("use crate::{port, types};"),
			rule:    "rust-util-not-pure",
			message: `line 15 names "crate::{"` + usesLayer,
		},
		{
			name:    "a pure function that reads a file",
			file:    utilFile,
			change:  adding("pub fn planted() {\n    let _ = std::fs::read(\"/etc/hosts\");\n}"),
			rule:    "rust-util-not-pure",
			message: `line 16 names "std::fs::read", a function in src/util reads and changes nothing outside, call a port in a controller`,
		},
		{
			name:    "a public function on the struct of an adapter",
			file:    readFile,
			change:  adding("impl ClipboardSystem {\n    pub fn clear(&self) {}\n}"),
			rule:    "rust-concrete-function",
			message: `line 15 adds the public function "clear" to the struct of the adapter, only the generated mod.rs decides what other code may call, write pub(super) fn`,
		},
		{
			name:    "a public function of the crate on the struct of an adapter",
			file:    readFile,
			change:  adding("impl ClipboardSystem {\n    pub(crate) const fn clear(&self) {}\n}"),
			rule:    "rust-concrete-function",
			message: `line 15 adds the public function "clear" to the struct of the adapter, only the generated mod.rs decides what other code may call, write pub(super) fn`,
		},
		{
			name:    "a function added to a type of another directory",
			file:    readFile,
			change:  adding("impl Cause {\n    pub fn planted(&self) {}\n}"),
			rule:    "rust-concrete-function",
			message: `line 14 adds functions to "Cause", a type of another directory, write a function without impl`,
		},
		{
			name:    "a static in a concrete function",
			file:    readFile,
			change:  adding("fn planted() {\n    static CALLS: u8 = 0;\n}"),
			rule:    "rust-concrete-function",
			message: `line 15 holds "static", keep the value in the struct of adapter.rs`,
		},
		{
			name:    "machine code in a concrete function",
			file:    readFile,
			change:  adding("fn planted() {\n    unsafe { std::arch::asm!(\"nop\") }\n}"),
			rule:    "rust-concrete-function",
			message: `line 15 holds "asm", use a crate that Cargo.toml lists`,
		},
		{
			name:    "machine code under another name in a concrete function",
			file:    readFile,
			change:  adding("use core::arch::{asm as quiet};"),
			rule:    "rust-concrete-function",
			message: `line 14 holds "asm", use a crate that Cargo.toml lists`,
		},
		{
			name:    "machine code through a renamed module in a concrete function",
			file:    readFile,
			change:  adding("use std::arch as machine;\nuse machine::asm as quiet;"),
			rule:    "rust-concrete-function",
			message: `line 15 holds "asm", use a crate that Cargo.toml lists`,
		},
		{
			name:    "an included file under another name in a concrete function",
			file:    readFile,
			change:  adding("use std::include as part;"),
			rule:    "rust-hidden-code",
			message: `line 14 hides code from the layer check with "include", a layer allows only cfg(test)`,
		},
		{
			name:    "a macro in a concrete function",
			file:    readFile,
			change:  adding("#[macro_export]\nmacro_rules! planted {\n    () => {};\n}"),
			rule:    "rust-concrete-function",
			message: `line 15 holds "macro_rules", write a function`,
		},
		{
			name:    "an attribute of a macro in a concrete function",
			file:    readFile,
			change:  adding("#[macro_export]\nmacro_rules! planted {\n    () => {};\n}"),
			rule:    "rust-concrete-function",
			message: `line 14 holds the attribute "macro_export", only derive and repr are allowed`,
		},
		{
			name:    "a module inside a concrete function",
			file:    readFile,
			change:  adding("mod planted {}"),
			rule:    "rust-concrete-function",
			message: `line 14 holds "mod", write one file for each helper`,
		},
		{
			name:    "a foreign library that Cargo.toml does not list",
			file:    readFile,
			change:  adding("unsafe extern \"C\" {\n    fn getpid() -> i32;\n}"),
			rule:    "rust-concrete-function",
			message: `line 14 holds "extern", use a crate that Cargo.toml lists`,
		},
		{
			name:    "a target in front of code of another layer",
			file:    "src/port/mod.rs",
			change:  adding("#[cfg(target_os = \"windows\")]\npub mod planted;"),
			rule:    "rust-hidden-code",
			message: `line 13 hides code from the layer check with "cfg", a layer allows only cfg(test)`,
		},
		{
			name:    "a target in front of other code of an adapter",
			file:    adapterMod,
			change:  adding("#[cfg(target_os = \"windows\")]\npub use clock_windows::ClockWindows;"),
			rule:    "rust-hidden-code",
			message: `line 12 hides code from the layer check with "cfg", a layer allows only cfg(test)`,
		},
		{
			name:    "a block for Unix that a person writes",
			file:    readFile,
			change:  adding("fn planted() {\n    #[cfg(unix)]\n    {}\n}"),
			rule:    "rust-hidden-code",
			message: `line 15 hides code from the layer check with "cfg", a layer allows only cfg(test)`,
		},
		{
			name:    "a block for Unix in a generated port",
			file:    "src/port/mod.rs",
			change:  adding("fn planted() {\n    #[cfg(unix)]\n    {}\n}"),
			rule:    "rust-hidden-code",
			message: `line 14 hides code from the layer check with "cfg", a layer allows only cfg(test)`,
		},
		{
			name:    "a block that the check on Linux never sees",
			file:    adapterMod,
			change:  adding("fn planted() {\n    #[cfg(not(unix))]\n    {}\n}"),
			rule:    "rust-hidden-code",
			message: `line 13 hides code from the layer check with "cfg", a layer allows only cfg(test)`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			root := copyOfTheCleanCrate(t)
			rewrite(t, root, test.file, test.change)

			findings := check(t, goldenpath.LayoutRust, root)
			if want := (goldenpath.Finding{Rule: test.rule, Path: test.file, Message: test.message}); !slices.Contains(findings, want) {
				t.Fatalf("no finding %s says %q, got %+v", test.rule, test.message, findings)
			}
		})
	}
}

func TestARightUseInsideTheOwnDirectoryPasses(t *testing.T) {
	tests := []struct {
		name string
		file string
		text string
	}{
		{name: "a driver names its own file", file: trayMenu, text: "fn used(_: crate::driver::tray::TrayDriver, _: super::TrayDriver) {}"},
		{name: "a module inside a driver uses its parent", file: trayMenu, text: "#[cfg(test)]\nmod tests {\n    use super::super::TrayDriver;\n    use super::TITLE;\n}"},
		{name: "a driver has a value with the name driver", file: trayMenu, text: "fn used(driver: u8) -> u8 {\n    driver\n}"},
		{name: "a driver uses the driver of a crate", file: trayMenu, text: "use rust_lsp_common::driver::LspDriver;\nfn used(_: rust_lsp_common::driver::Calls) {}"},
		{name: "a value with the name asm in a concrete function", file: readFile, text: "fn used(asm: u8) -> bool {\n    asm != 2\n}"},
		{name: "a guard inside a concrete function", file: readFile, text: "fn used() {\n    struct Guard(u8);\n    impl Drop for Guard {\n        fn drop(&mut self) {}\n    }\n    let _ = Guard(1);\n}"},
		{name: "a private function on the struct of an adapter", file: readFile, text: "impl ClipboardSystem {\n    pub(super) fn clear(&self) {}\n    fn count(&self) {}\n}"},
		{name: "a text that lives as long as the program", file: readFile, text: "const NAME: &'static str = \"static mod\";\n\n#[derive(Clone)]\n#[repr(C)]\nstruct Place(u8);"},
		{name: "a function that Windows calls back", file: readFile, text: "extern \"system\" fn window(_: isize) -> isize {\n    0\n}"},
		{name: "an answer that hides its type", file: readFile, text: "fn used() -> impl Fn(u8) -> u8 {\n    |value| value\n}"},
		{name: "a pure function uses another pure function", file: utilFile, text: "pub fn used(text: &str) -> String {\n    crate::util::line_ends::with_unix_line_ends(text) + &super::line_ends::with_unix_line_ends(text)\n}"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			root := copyOfTheCleanCrate(t)
			rewrite(t, root, test.file, adding(test.text))

			if findings := check(t, goldenpath.LayoutRust, root); len(findings) != 0 {
				t.Fatalf("a right use was refused: %+v", findings)
			}
		})
	}
}
