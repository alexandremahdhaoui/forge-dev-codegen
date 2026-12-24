package goldenpath_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
)

const (
	manifestFile   = "Cargo.toml"
	controllerFile = "src/controller/greeting_controller.rs"
	adapterFile    = "src/adapter/zz_generated_greeting_sqlite.rs"
	driverFile     = "src/driver/zz_generated_http_driver.rs"
)

func copyOfTheCleanCrate(t *testing.T) string {
	t.Helper()

	root := filepath.Join(t.TempDir(), "hello")
	if err := os.CopyFS(root, os.DirFS("testdata/rust-clean")); err != nil {
		t.Fatalf("copying the clean crate: %v", err)
	}

	return root
}

func rewrite(t *testing.T, root, file string, change func(string) string) {
	t.Helper()

	path := filepath.Join(root, file)

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	changed := change(string(content))
	if changed == string(content) {
		t.Fatalf("the change left %s as it was", file)
	}

	if err := os.WriteFile(path, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
}

func adding(text string) func(string) string {
	return func(content string) string { return content + "\n" + text + "\n" }
}

func writingByHand(text string) func(string) string {
	return func(content string) string {
		_, body, _ := strings.Cut(content, "\n")

		return "\n" + adding(text)(body)
	}
}

func replacing(old, replacement string) func(string) string {
	return func(content string) string { return strings.Replace(content, old, replacement, 1) }
}

func TestARuleRefusesEveryWayAroundTheLayerCheck(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		change  func(string) string
		rule    string
		message string
	}{
		{
			name:    "a dependency that every layer reaches",
			file:    manifestFile,
			change:  replacing("[dependencies]\n", "[dependencies]\nwalkdir = \"2\"\n"),
			rule:    "rust-dependency-without-layer",
			message: `every layer reaches the dependency "walkdir", set optional = true and list "dep:walkdir" under the feature of its layer`,
		},
		{
			name:    "a dependency under a second name",
			file:    manifestFile,
			change:  replacing("[dependencies]\n", "[dependencies]\nserde = { package = \"walkdir\", version = \"2\" }\n"),
			rule:    "rust-dependency-without-layer",
			message: `every layer reaches the dependency "walkdir", set optional = true and list "dep:serde" under the feature of its layer`,
		},
		{
			name:    "a dependency of one target",
			file:    manifestFile,
			change:  adding("[target.'cfg(unix)'.dependencies]\nrustix = \"1\""),
			rule:    "rust-dependency-without-layer",
			message: `every layer reaches the dependency "rustix", set optional = true and list "dep:rustix" under the feature of its layer`,
		},
		{
			name:    "a test dependency that repeats a dependency of one layer",
			file:    manifestFile,
			change:  adding("[dev-dependencies]\ntokio = \"1\""),
			rule:    "rust-dependency-without-layer",
			message: `the test dependency "tokio" repeats a dependency of one layer, every layer would reach it during the layer check`,
		},
		{
			name:    "a crate under the feature of the controllers",
			file:    manifestFile,
			change:  replacing(`layer-controller = ["layer-port", `, `layer-controller = ["layer-port", "dep:tokio", `),
			rule:    "rust-layer-feature",
			message: `the feature "layer-controller" lists [dep:tokio], it must hold [layer-port, layer-controller-port] and no crate`,
		},
		{
			name:    "a controller feature that turns the adapters on",
			file:    manifestFile,
			change:  replacing(`layer-controller = ["layer-port", `, `layer-controller = ["layer-port", "layer-adapter", `),
			rule:    "rust-layer-feature",
			message: `the feature "layer-controller" enables [layer-adapter, layer-controller-port, layer-port], it must hold [layer-port, layer-controller-port] and no crate`,
		},
		{
			name:    "a driver feature that turns the adapter ports on",
			file:    manifestFile,
			change:  replacing(`layer-driver = ["layer-controller-port", `, `layer-driver = ["layer-controller-port", "layer-port", `),
			rule:    "rust-layer-feature",
			message: `the feature "layer-driver" enables [layer-controller-port, layer-port], it must hold [layer-controller-port] and the crates of its layer`,
		},
		{
			name:    "a driver feature that turns the adapters on through another feature",
			file:    manifestFile,
			change:  replacing(`layer-driver = ["layer-controller-port", `, "quiet = [\"layer-adapter\"]\nlayer-driver = [\"layer-controller-port\", \"quiet\", "),
			rule:    "rust-layer-feature",
			message: `the feature "layer-driver" enables [layer-controller-port, quiet], it must hold [layer-controller-port] and the crates of its layer`,
		},
		{
			name:    "a missing feature",
			file:    manifestFile,
			change:  replacing("default = [\"layer-main\"]\n", ""),
			rule:    "rust-layer-feature",
			message: `the feature "default" is missing, it must hold [layer-main] and no crate`,
		},
		{
			name:    "a cfg attribute in a controller",
			file:    controllerFile,
			change:  adding("#[cfg(feature = \"layer-adapter\")]\nuse crate::adapter::greeting_sqlite::GreetingSqlite;"),
			rule:    "rust-hidden-code",
			message: `line 12 hides code from the layer check with "cfg", a layer allows only cfg(test)`,
		},
		{
			name:    "the generated cfg attribute of an implementation in a hand written controller",
			file:    controllerFile,
			change:  adding("#[cfg(feature = \"layer-controller\")]\nfn planted() {}"),
			rule:    "rust-hidden-code",
			message: `line 12 hides code from the layer check with "cfg", a layer allows only cfg(test)`,
		},
		{
			name:    "the generated cfg attribute of an implementation in a driver",
			file:    driverFile,
			change:  adding("#[cfg(feature = \"layer-controller\")]\nfn planted() {}"),
			rule:    "rust-hidden-code",
			message: `line 24 hides code from the layer check with "cfg", a layer allows only cfg(test)`,
		},
		{
			name:    "a cfg attribute in a driver",
			file:    driverFile,
			change:  adding("#[cfg_attr(all(), allow(dead_code))]\nfn planted() {}"),
			rule:    "rust-hidden-code",
			message: `line 24 hides code from the layer check with "cfg_attr", a layer allows only cfg(test)`,
		},
		{
			name:    "a module with a path attribute",
			file:    controllerFile,
			change:  adding("#[path = \"../../hack/hidden.rs\"]\nmod hidden;"),
			rule:    "rust-hidden-code",
			message: `line 12 hides code from the layer check with "#[path", a layer allows only cfg(test)`,
		},
		{
			name:    "an included file",
			file:    adapterFile,
			change:  adding("include!(\"../../hack/hidden.txt\");"),
			rule:    "rust-hidden-code",
			message: `line 19 hides code from the layer check with "include!", a layer allows only cfg(test)`,
		},
		{
			name:    "an adapter that uses another adapter",
			file:    adapterFile,
			change:  writingByHand("use crate::adapter::greeting_memory::GreetingMemory;"),
			rule:    "rust-adapter-uses-adapter",
			message: `line 19 names "adapter", an adapter uses only ports and types through a path that starts with crate`,
		},
		{
			name:    "an adapter that uses another adapter through super",
			file:    adapterFile,
			change:  writingByHand("fn planted(_: super::greeting_memory::GreetingMemory) {}"),
			rule:    "rust-adapter-uses-adapter",
			message: `line 19 names "super", an adapter uses only ports and types through a path that starts with crate`,
		},
		{
			name:    "a crate root that gives an adapter a second path",
			file:    "src/lib.rs",
			change:  adding("pub use crate::adapter::greeting_sqlite::GreetingSqlite as Quiet;"),
			rule:    "rust-module-root",
			message: "line 17 gives a layer a second path, this file holds only mod lines",
		},
		{
			name:    "a function in the crate root",
			file:    "src/lib.rs",
			change:  adding("pub fn read() -> std::io::Result<Vec<u8>> {\n    std::fs::read(\"planted\")\n}"),
			rule:    "rust-module-root",
			message: "line 17 holds other code, this file holds only mod lines",
		},
		{
			name:    "a second name of the crate in the crate root",
			file:    "src/lib.rs",
			change:  adding("extern crate self as quiet;"),
			rule:    "rust-module-root",
			message: "line 17 holds other code, this file holds only mod lines",
		},
		{
			name:    "a module with a body in the crate root",
			file:    "src/lib.rs",
			change:  adding("pub mod planted { pub fn read() {} }"),
			rule:    "rust-module-root",
			message: "line 17 holds other code, this file holds only mod lines",
		},
		{
			name:    "an extra feature that turns a layer on",
			file:    manifestFile,
			change:  replacing("layer-port = []\n", "layer-port = []\nquiet = [\"layer-adapter\"]\n"),
			rule:    "rust-layer-feature",
			message: `the feature "quiet" names a layer, only the features default, layer-port, layer-controller-port, layer-controller, layer-adapter, layer-driver and layer-main may do this`,
		},
		{
			name:    "an extra feature with the name of a layer",
			file:    manifestFile,
			change:  replacing("layer-port = []\n", "layer-port = []\nlayer-quiet = []\n"),
			rule:    "rust-layer-feature",
			message: `the feature "layer-quiet" names a layer, only the features default, layer-port, layer-controller-port, layer-controller, layer-adapter, layer-driver and layer-main may do this`,
		},
		{
			name:    "a cfg that a macro turns into an attribute",
			file:    controllerFile,
			change:  adding("macro_rules! gated {\n    ($gate:meta) => {\n        #[$gate]\n        fn planted() {}\n    };\n}\n\ngated!(cfg(feature = \"layer-adapter\"));"),
			rule:    "rust-hidden-code",
			message: `line 19 hides code from the layer check with "cfg", a layer allows only cfg(test)`,
		},
		{
			name:    "a cfg that is always false and that a macro turns into an attribute",
			file:    controllerFile,
			change:  adding("gated!(cfg(false));"),
			rule:    "rust-hidden-code",
			message: `line 12 hides code from the layer check with "cfg", a layer allows only cfg(test)`,
		},
		{
			name:    "an attribute that a macro builds from parts",
			file:    controllerFile,
			change:  adding("macro_rules! gated {\n    ($name:ident $body:tt) => {\n        #[$name $body]\n        fn planted() {}\n    };\n}"),
			rule:    "rust-hidden-code",
			message: `line 14 hides code from the layer check with "#[$name $", a layer allows only cfg(test)`,
		},
		{
			name:    "a cfg macro in a controller",
			file:    controllerFile,
			change:  adding("fn planted() -> bool {\n    cfg!(feature = \"layer-adapter\")\n}"),
			rule:    "rust-hidden-code",
			message: `line 13 hides code from the layer check with "cfg!", a layer allows only cfg(test)`,
		},
		{
			name:    "a cfg inside the test form of an attribute",
			file:    controllerFile,
			change:  adding("#[cfg_attr(test, cfg(not(feature = \"layer-adapter\")))]\nfn planted() {}"),
			rule:    "rust-hidden-code",
			message: `line 12 hides code from the layer check with "cfg", a layer allows only cfg(test)`,
		},
		{
			name:    "an adapter behind a struct with a test field",
			file:    controllerFile,
			change:  adding("struct Hand {\n    #[cfg(test)]\n    probe: u8,\n}\n\nimpl crate::port::greeting_store::GreetingStore for Hand {}"),
			rule:    "rust-hand-written-adapter",
			message: `line 17 implements or renames the port "GreetingStore", only a generated adapter implements a port`,
		},
		{
			name:    "an adapter behind a struct whose last test field has no comma",
			file:    controllerFile,
			change:  adding("struct Hand {\n    #[cfg(test)]\n    probe: std::collections::HashMap<u8, u8>\n}\n\nimpl crate::port::greeting_store::GreetingStore for Hand {}"),
			rule:    "rust-hand-written-adapter",
			message: `line 17 implements or renames the port "GreetingStore", only a generated adapter implements a port`,
		},
		{
			name:    "an adapter behind an enum with a test variant",
			file:    controllerFile,
			change:  adding("enum Hand {\n    #[cfg(test)]\n    Probe(u8, u8),\n    Real,\n}\n\nimpl crate::port::greeting_store::GreetingStore for Hand {}"),
			rule:    "rust-hand-written-adapter",
			message: `line 18 implements or renames the port "GreetingStore", only a generated adapter implements a port`,
		},
		{
			name:    "an adapter behind a function with a test parameter",
			file:    controllerFile,
			change:  adding("struct Hand;\n\nfn planted(#[cfg(test)] _probe: u8) { impl crate::port::greeting_store::GreetingStore for Hand {} }"),
			rule:    "rust-hand-written-adapter",
			message: `line 14 implements or renames the port "GreetingStore", only a generated adapter implements a port`,
		},
		{
			name:    "an adapter behind a match with a test arm",
			file:    controllerFile,
			change:  adding("struct Hand;\n\nfn planted(width: u8) -> u8 {\n    match width {\n        #[cfg(test)]\n        7 if width < 9 => u8::max(1, 2),\n        _ => { impl crate::port::greeting_store::GreetingStore for Hand {} 0 }\n    }\n}"),
			rule:    "rust-hand-written-adapter",
			message: `line 18 implements or renames the port "GreetingStore", only a generated adapter implements a port`,
		},
		{
			name:    "an adapter that hands the word adapter to a macro of the crate",
			file:    adapterFile,
			change:  writingByHand("macro_rules! path_to {\n    ($layer:ident) => {\n        crate::$layer::greeting_memory::GreetingMemory\n    };\n}\nfn planted(_: path_to!(adapter)) {}"),
			rule:    "rust-adapter-uses-adapter",
			message: `line 24 names "adapter", an adapter uses only ports and types through a path that starts with crate`,
		},
		{
			name:    "an adapter that imports another adapter in a group",
			file:    adapterFile,
			change:  writingByHand("use crate::{adapter as quiet, port};"),
			rule:    "rust-adapter-uses-adapter",
			message: `line 19 names "adapter", an adapter uses only ports and types through a path that starts with crate`,
		},
		{
			name:    "an adapter inside a controller file",
			file:    controllerFile,
			change:  adding("struct Hand;\n\nimpl crate::port::greeting_store::GreetingStore for Hand {}"),
			rule:    "rust-hand-written-adapter",
			message: `line 14 implements or renames the port "GreetingStore", only a generated adapter implements a port`,
		},
		{
			name:    "a port with a second name inside a controller file",
			file:    controllerFile,
			change:  adding("use crate::port::greeting_store::GreetingStore as Quiet;"),
			rule:    "rust-hand-written-adapter",
			message: `line 12 implements or renames the port "GreetingStore", only a generated adapter implements a port`,
		},
		{
			name:    "a macro that implements a port inside a controller file",
			file:    controllerFile,
			change:  adding("macro_rules! adapt {\n    ($port:path) => {\n        impl $port for Hand {}\n    };\n}"),
			rule:    "rust-hand-written-adapter",
			message: `line 14 implements or renames the port "$port", only a generated adapter implements a port`,
		},
		{
			name:    "an adapter inside a hand written main",
			file:    "src/bin/hello_cli.rs",
			change:  replacing("fn main() {", "struct Hand;\n\nimpl hello::port::greeting_store::GreetingStore for Hand {}\n\nfn main() {"),
			rule:    "rust-hand-written-adapter",
			message: `line 3 implements or renames the port "GreetingStore", only a generated adapter implements a port`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := copyOfTheCleanCrate(t)
			rewrite(t, root, test.file, test.change)

			findings := check(t, goldenpath.LayoutRust, root)
			if want := (goldenpath.Finding{Rule: test.rule, Path: test.file, Message: test.message}); !slices.Contains(findings, want) {
				t.Fatalf("no finding %s says %q, got %+v", test.rule, test.message, findings)
			}
		})
	}
}

func TestAnAdapterThatNoGeneratorWroteIsRefusedAlsoWhenModRsMountsIt(t *testing.T) {
	for _, name := range []string{"hand", "zz_generated_hand"} {
		t.Run(name, func(t *testing.T) {
			root := copyOfTheCleanCrate(t)
			rewrite(t, root, "src/adapter/mod.rs", adding("pub mod "+name+";"))

			file := "src/adapter/" + name + ".rs"
			if err := os.WriteFile(filepath.Join(root, file), []byte("pub struct Hand;\n\nimpl crate::port::greeting_store::GreetingStore for Hand {}\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			want := []goldenpath.Finding{{
				Rule:    "rust-hand-written-adapter",
				Path:    file,
				Message: "no generator wrote this file, an adapter comes from a generator of forge-dev-codegen",
			}}

			if findings := check(t, goldenpath.LayoutRust, root); !slices.Equal(findings, want) {
				t.Fatalf("got %+v, want %+v", findings, want)
			}
		})
	}
}

func TestNoRuleRefusesHarmlessCodeThatLooksLikeAWayAroundTheLayerCheck(t *testing.T) {
	tests := []struct {
		name string
		file string
		text string
	}{
		{
			name: "test code of an adapter uses the parent module and another adapter",
			file: adapterFile,
			text: "#[cfg(test)]\nmod tests {\n    use super::*;\n    use crate::adapter::greeting_memory::GreetingMemory;\n\n    fn brace() -> char {\n        '{'\n    }\n}",
		},
		{
			name: "test code of a controller implements a port",
			file: controllerFile,
			text: "#[cfg(test)]\nmod tests {\n    struct Fake;\n\n    impl crate::port::greeting_store::GreetingStore for Fake {}\n}",
		},
		{
			name: "comments and strings of an adapter name another adapter",
			file: adapterFile,
			text: "/* super /* adapter */ super */\nfn planted<'a>(_: &'a str) -> [&'static str; 3] {\n    [\"the \\\" adapter\", r#\"a \" super\"#, \"cfg\"]\n}",
		},
		{
			name: "a parameter with the name cfg",
			file: controllerFile,
			text: "pub struct Limits {\n    pub width: u16,\n}\n\npub fn width_of(cfg: &Limits) -> u16 {\n    cfg.width\n}",
		},
		{
			name: "an adapter with a function for its own directory and a parameter with the name adapter",
			file: adapterFile,
			text: "pub(super) fn width_of(adapter: u16) -> u16 {\n    adapter\n}\n\npub(in crate::adapter) fn height() {}\n\nfn show(adapter: u16) {\n    println!(\"{}\", adapter)\n}",
		},
		{
			name: "test items with commas between angle brackets",
			file: controllerFile,
			text: "struct Fake<A, B>(A, B);\n\n#[cfg(test)]\nimpl<A, B> crate::port::greeting_store::GreetingStore for Fake<A, B> {}\n\n#[cfg(test)]\n#[allow(dead_code)]\npub(crate) const fn probe<A, B>() {}\n\n#[cfg(test)]\nconst PAIR: (u8, u8) = (1, 2);",
		},
		{
			name: "a test arm whose pattern has braces",
			file: adapterFile,
			text: "fn planted(place: (u8,)) -> u8 {\n    match place {\n        #[cfg(test)]\n        Place { width } | Place { width } => { super::probe::<u8, u8>(width) }\n        _ => 0,\n    }\n}",
		},
		{
			name: "a macro that hands an attribute on",
			file: controllerFile,
			text: "macro_rules! width {\n    ($(#[$note:meta])* $name:ident) => {\n        $(#[$note])*\n        pub struct $name;\n    };\n}",
		},
		{
			name: "an implementation for a type that holds a port",
			file: controllerFile,
			text: "struct Hand<S>(S);\n\nimpl<S: crate::port::greeting_store::GreetingStore> Clone for Hand<S> {}",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := copyOfTheCleanCrate(t)

			var want []goldenpath.Finding
			if test.file == adapterFile {
				rewrite(t, root, test.file, writingByHand(test.text))

				want = []goldenpath.Finding{refusedAsWrittenByHand(test.file)}
			} else {
				rewrite(t, root, test.file, adding(test.text))
			}

			if findings := check(t, goldenpath.LayoutRust, root); !slices.Equal(findings, want) {
				t.Fatalf("harmless code was refused, got %+v, want %+v", findings, want)
			}
		})
	}
}

func refusedAsWrittenByHand(file string) goldenpath.Finding {
	return goldenpath.Finding{
		Rule:    "rust-hand-written-adapter",
		Path:    file,
		Message: "no generator wrote this file, an adapter comes from a generator of forge-dev-codegen",
	}
}

func TestOnlyAGeneratedAdapterSharesAGeneratedFileOfItsOwnDirectory(t *testing.T) {
	const (
		header  = "// Code generated by hexagonal-rust (forge-dev-codegen). DO NOT EDIT.\n"
		shared  = "src/adapter/zz_generated_run_files.rs"
		sharing = "src/adapter/zz_generated_run_journal.rs"
	)

	sources := map[string]string{
		shared:  "pub struct Place;\n",
		sharing: "use crate::adapter::run_files::Place;\n\npub struct Journal(pub Place);\n",
	}

	for name, test := range map[string]struct {
		header string
		want   []goldenpath.Finding
	}{
		"a generated pair": {header: header},
		"a copy written by hand under the generated names": {want: []goldenpath.Finding{
			{
				Rule:    "rust-adapter-uses-adapter",
				Path:    sharing,
				Message: `line 1 names "adapter", an adapter uses only ports and types through a path that starts with crate`,
			},
			refusedAsWrittenByHand(shared),
			refusedAsWrittenByHand(sharing),
		}},
	} {
		t.Run(name, func(t *testing.T) {
			root := copyOfTheCleanCrate(t)
			rewrite(t, root, "src/adapter/mod.rs", adding("pub mod zz_generated_run_files;\npub mod zz_generated_run_journal;"))

			for file, source := range sources {
				if err := os.WriteFile(filepath.Join(root, file), []byte(test.header+source), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			if findings := check(t, goldenpath.LayoutRust, root); !slices.Equal(findings, test.want) {
				t.Fatalf("got %+v, want %+v", findings, test.want)
			}
		})
	}
}

func TestARepositoryNamesTheCratesThatEveryLayerMayUse(t *testing.T) {
	root := copyOfTheCleanCrate(t)
	rewrite(t, root, manifestFile, replacing("[dependencies]\n", "[dependencies]\nregex = \"1\"\n"))

	findings, err := goldenpath.Check(goldenpath.Options{Layout: goldenpath.LayoutRust, RootDir: root, CratesOfEveryLayer: []string{"regex"}})
	if err != nil {
		t.Fatal(err)
	}

	if len(findings) != 0 {
		t.Fatalf("the named crate was refused, got %+v", findings)
	}
}

func TestTheClippyConfigurationIsALinkToTheGeneratedList(t *testing.T) {
	tests := []struct {
		name   string
		change func(root string) error
		path   string
	}{
		{
			name:   "a removed link",
			change: func(root string) error { return os.Remove(filepath.Join(root, "clippy.toml")) },
			path:   "clippy.toml",
		},
		{
			name: "a file in place of the link",
			change: func(root string) error {
				if err := os.Remove(filepath.Join(root, "clippy.toml")); err != nil {
					return err
				}

				return os.WriteFile(filepath.Join(root, "clippy.toml"), nil, 0o644)
			},
			path: "clippy.toml",
		},
		{
			name:   "a hidden file that clippy prefers",
			change: func(root string) error { return os.WriteFile(filepath.Join(root, ".clippy.toml"), nil, 0o644) },
			path:   ".clippy.toml",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := copyOfTheCleanCrate(t)
			if err := test.change(root); err != nil {
				t.Fatal(err)
			}

			if _, ok := findingFor(check(t, goldenpath.LayoutRust, root), "rust-clippy-link", test.path); !ok {
				t.Fatalf("no finding names %s", test.path)
			}
		})
	}
}
