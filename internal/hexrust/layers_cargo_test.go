package hexrust_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargotest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clippylist"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layercheck"
)

const layeredCrateManifest = `[workspace]

[package]
name = "songe-hello"
version = "0.1.0"
edition = "2021"
build = "zz_generated_build.rs"

[[bin]]
name = "songe-hello-node"
path = "src/bin/zz_generated_songe_hello_node.rs"

[features]
default = ["layer-main"]
layer-port = []
layer-controller-port = []
layer-controller = ["layer-port", "layer-controller-port"]
layer-adapter = ["layer-port", "dep:reqwest", "dep:rusqlite", "dep:tokio", "dep:tonic", "dep:tonic-prost"]
layer-driver = ["layer-controller-port", "dep:axum", "dep:tokio", "dep:tonic", "dep:tonic-prost"]
layer-main = ["layer-adapter", "layer-controller", "layer-driver", "dep:anyhow", "dep:tokio"]

[dependencies]
anyhow = { version = "1", optional = true }
axum = { version = "0.8", optional = true }
chrono = "0.4"
getrandom = "0.4"
rand = "0.10"
uuid = { version = "1", features = ["v4", "v7"] }
prost = "0.14"
reqwest = { version = "0.13", default-features = false, optional = true }
rusqlite = { version = "0.40", features = ["bundled"], optional = true }
serde = { version = "1", features = ["derive"] }
serde_json = "1"
thiserror = "2"
tokio = { version = "1", features = ["full"], optional = true }
tonic = { version = "0.14", optional = true }
tonic-prost = { version = "0.14", optional = true }

[dev-dependencies]
mockall = "0.15"

[build-dependencies]
protox = "0.9"
tonic-prost-build = "0.14"
`

const plantedController = "src/rest/controller/greeting_controller.rs"

var fileOfLayer = map[string]string{
	"types":      "src/rest/types/zz_generated_greeting.rs",
	"port":       "src/rest/port/zz_generated_greeting_store.rs",
	"controller": plantedController,
	"adapter":    "src/rest/adapter/zz_generated_greeting_sqlite.rs",
	"driver":     "src/rest/driver/zz_generated_http_driver.rs",
	handDriver:   "src/rest/driver/hand_driver.rs",
	handAdapter:  "src/rest/adapter/hand_adapter.rs",
}

const (
	handDriver  = "hand written driver"
	handAdapter = "hand written adapter"
)

const handDriverSource = `use std::sync::Arc;

use crate::rest::controller::GreetingController;

pub struct HandDriver {
    pub controller: Arc<dyn GreetingController + Send + Sync>,
}
`

const heldAdapterPort = "pub struct PlantedN {\n    pub store: std::sync::Arc<dyn crate::rest::port::greeting_store::GreetingStore + Send + Sync>,\n}"

type layerItem struct{ cell, layer, path string }

var itemOfLayer = map[string]layerItem{
	"port":       {"rest::", "port", "greeting_store::GreetingStoreError"},
	"controller": {"rest::", "controller", "GreetingControllerImpl"},
	"adapter":    {"rest::", "adapter", "greeting_sqlite::GreetingSqliteStore"},
	"driver":     {"rest::", "driver", "http_driver::HttpDriver"},
	"config":     {"", "config", "SongeHelloConfig"},
}

var forbiddenUses = [][2]string{
	{"types", "port"},
	{"types", "controller"},
	{"types", "adapter"},
	{"types", "driver"},
	{"port", "controller"},
	{"port", "adapter"},
	{"port", "driver"},
	{"controller", "adapter"},
	{"controller", "driver"},
	{"controller", "config"},
	{"adapter", "controller"},
	{"adapter", "driver"},
	{handAdapter, "adapter"},
	{handAdapter, "controller"},
	{handAdapter, "driver"},
	{"driver", "adapter"},
	{"driver", "port"},
	{"driver", "controller"},
	{handDriver, "port"},
	{handDriver, "controller"},
	{handDriver, "adapter"},
}

var formsOfUse = map[string]string{
	"a use line":              "use crate::CELLLAYER::ITEM as PlantedN;\nfn planted_N(_: Option<PlantedN>) {}",
	"a path in a function":    "fn planted_N() {\n    let _: Option<crate::CELLLAYER::ITEM> = None;\n}",
	"a super path":            "fn planted_N() {\n    let _: Option<UP::LAYER::ITEM> = None;\n}",
	"a grouped use":           "use crate::CELL{LAYER::ITEM as PlantedN};\nfn planted_N(_: Option<PlantedN>) {}",
	"a use on many lines":     "use crate::CELL{\n    LAYER::ITEM as PlantedN,\n};\nfn planted_N(_: Option<PlantedN>) {}",
	"a renamed crate":         "use crate as base_N;\nfn planted_N(_: Option<base_N::CELLLAYER::ITEM>) {}",
	"a glob import":           "mod planted_N {\n    use super::UP::*;\n    fn planted(_: Option<LAYER::ITEM>) {}\n}",
	"a type alias":            "type PlantedN = crate::CELLLAYER::ITEM;",
	"a macro":                 "macro_rules! planted_N {\n    ($layer:ident) => {\n        crate::CELL$layer::ITEM\n    };\n}\nfn planted_N(_: Option<planted_N!(LAYER)>) {}",
	"a re export in the root": "",
}

type plant struct {
	name  string
	file  string
	first int
	last  int
}

func (p plant) holds(file string, line int) bool {
	return p.file == file && p.first <= line && line <= p.last
}

func appendTo(t *testing.T, root, file, text string) (first, last int) {
	t.Helper()

	path := filepath.Join(root, file)

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	before := string(content)
	if err := os.WriteFile(path, []byte(before+text+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	first = strings.Count(before, "\n") + 1

	return first, first + strings.Count(text, "\n")
}

func plantEveryForbiddenUse(t *testing.T, root string) []plant {
	t.Helper()

	var plants []plant

	for _, use := range forbiddenUses {
		for form, text := range formsOfUse {
			item, file := itemOfLayer[use[1]], fileOfLayer[use[0]]
			if text == "" {
				file, text = "src/lib.rs", "pub use crate::CELLLAYER::ITEM as PlantedN;"
			}

			up := "super::super"
			if item.cell == "" {
				up = "super::super::super"
			}

			text = strings.NewReplacer(
				"CELL", item.cell, "LAYER", item.layer, "ITEM", item.path, "UP", up,
				"PlantedN", fmt.Sprintf("Planted%d", len(plants)), "_N", fmt.Sprintf("_%d", len(plants)),
			).Replace(text)

			first, last := appendTo(t, root, file, text)
			plants = append(plants, plant{name: use[0] + " to " + use[1] + " with " + form, file: file, first: first, last: last})
		}
	}

	for _, layer := range []string{"driver", handDriver} {
		text := strings.ReplaceAll(heldAdapterPort, "PlantedN", fmt.Sprintf("Planted%d", len(plants)))
		first, last := appendTo(t, root, fileOfLayer[layer], text)
		plants = append(plants, plant{name: layer + " that holds an adapter port", file: fileOfLayer[layer], first: first, last: last})
	}

	return plants
}

func standUpTheLayeredCrate(t *testing.T) string {
	t.Helper()

	_, root := standUpTheNodeCrate(t)
	write := writeUnder(t, root)

	write("Cargo.toml", layeredCrateManifest)
	write(clippylist.File, generateHello(t, root, helloWiring)[clippylist.File])
	write(fileOfLayer[handDriver], handDriverSource)
	appendTo(t, root, "src/rest/driver/mod.rs", "pub mod hand_driver;")
	write(fileOfLayer[handAdapter], "pub struct HandAdapter;\n")
	appendTo(t, root, "src/rest/adapter/mod.rs", "pub mod hand_adapter;")

	if err := os.Symlink(clippylist.File, filepath.Join(root, clippylist.Link)); err != nil {
		t.Fatal(err)
	}

	cargotest.ShareLibraries(t, root, "layer-check")

	return root
}

type cargoError struct {
	Message struct {
		Code *struct {
			Code string `json:"code"`
		} `json:"code"`
		Level string `json:"level"`
		Spans []struct {
			File  string `json:"file_name"`
			First int    `json:"line_start"`
			Last  int    `json:"line_end"`
		} `json:"spans"`
	} `json:"message"`
}

func errorsOfTheEditorCommand(t *testing.T, root string) []cargoError {
	t.Helper()

	var out strings.Builder
	if err := layercheck.PrintMessages(context.Background(), filepath.Join(root, plantedController), &out); err != nil {
		t.Fatalf("running the command of the editor: %v", err)
	}

	var found []cargoError

	for line := range strings.Lines(out.String()) {
		var message cargoError
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			t.Fatalf("the editor cannot read %q: %v", line, err)
		}

		if message.Message.Level == "error" {
			found = append(found, message)
		}
	}

	return found
}

func TestTheGeneratedCrateKeepsItsLayersApart(t *testing.T) {
	t.Parallel()

	root := standUpTheLayeredCrate(t)

	failures, err := layercheck.Check(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}

	if len(failures) != 0 {
		t.Fatalf("the generated crate breaks its own layers: %+v", failures)
	}

	if found := errorsOfTheEditorCommand(t, root); len(found) != 0 {
		t.Fatalf("the editor shows an error in the generated crate: %+v", found)
	}
}

func TestNoFormOfAForbiddenUseBetweenTwoLayersPasses(t *testing.T) {
	t.Parallel()

	root := standUpTheLayeredCrate(t)
	plants := plantEveryForbiddenUse(t, root)

	caught := map[string]bool{}

	for _, message := range errorsOfTheEditorCommand(t, root) {
		for _, span := range message.Message.Spans {
			for _, planted := range plants {
				if planted.holds(span.File, span.First) {
					caught[planted.name] = true
				}
			}
		}
	}

	findings, err := goldenpath.Check(goldenpath.Options{Layout: goldenpath.LayoutRust, RootDir: root})
	if err != nil {
		t.Fatal(err)
	}

	for _, finding := range findings {
		var line int
		if _, err := fmt.Sscanf(finding.Message, "line %d ", &line); err != nil {
			continue
		}

		for _, planted := range plants {
			if planted.holds(finding.Path, line) {
				caught[planted.name] = true
			}
		}
	}

	for _, planted := range plants {
		if !caught[planted.name] {
			t.Errorf("nothing refuses %s", planted.name)
		}
	}

	t.Logf("%d of %d planted uses are refused", len(caught), len(plants))
}

const forbiddenCalls = `std::fs::read(p)
std::fs::read_to_string(p)
std::fs::write(p, "")
std::fs::remove_file(p)
std::fs::metadata(p)
std::fs::symlink_metadata(p)
std::fs::rename(p, p)
std::fs::copy(p, p)
std::fs::hard_link(p, p)
std::fs::soft_link(p, p)
std::fs::read_link(p)
std::fs::canonicalize(p)
std::fs::create_dir(p)
std::fs::create_dir_all(p)
std::fs::remove_dir(p)
std::fs::remove_dir_all(p)
std::fs::read_dir(p)
std::fs::set_permissions(p, todo!())
std::fs::exists(p)
std::fs::File::open(p)
std::fs::File::create(p)
std::fs::File::create_new(p)
std::fs::File::options()
std::fs::OpenOptions::new()
std::fs::DirBuilder::new()
std::os::unix::fs::symlink(p, p)
std::os::unix::fs::chown(p, None, None)
std::os::unix::fs::fchown(std::io::stdin(), None, None)
std::os::unix::fs::lchown(p, None, None)
std::os::unix::fs::chroot(p)
std::path::Path::new(p).exists()
std::path::Path::new(p).try_exists()
std::path::Path::new(p).is_file()
std::path::Path::new(p).is_dir()
std::path::Path::new(p).is_symlink()
std::path::Path::new(p).metadata()
std::path::Path::new(p).symlink_metadata()
std::path::Path::new(p).read_dir()
std::path::Path::new(p).read_link()
std::path::Path::new(p).canonicalize()
std::path::absolute(p)
tokio::fs::read(p)
tokio::fs::read_to_string(p)
tokio::fs::write(p, "")
tokio::fs::remove_file(p)
tokio::fs::File::open(p)
tokio::fs::File::create(p)
tokio::fs::OpenOptions::new()
std::net::TcpStream::connect(p)
std::net::TcpListener::bind(p)
std::net::UdpSocket::bind(p)
std::net::ToSocketAddrs::to_socket_addrs(p)
std::os::unix::net::UnixStream::connect(p)
std::os::unix::net::UnixStream::pair()
std::os::unix::net::UnixListener::bind(p)
std::os::unix::net::UnixDatagram::unbound()
tokio::net::TcpStream::connect(p)
tokio::net::UdpSocket::bind(p)
reqwest::get(p)
reqwest::Client::new()
std::process::Command::new(p)
std::process::id()
std::os::unix::process::parent_id()
tokio::process::Command::new(p)
std::time::Instant::now()
std::time::SystemTime::now()
std::time::SystemTime::UNIX_EPOCH.elapsed()
chrono::Utc::now()
chrono::Utc::today()
chrono::Local::now()
chrono::Local::today()
uuid::Uuid::now_v7()
uuid::Uuid::new_v4()
rand::random::<u64>()
rand::rng()
getrandom::fill(&mut [0u8])
std::hash::RandomState::new()
std::thread::sleep(std::time::Duration::ZERO)
std::thread::spawn(|| {})
tokio::time::Instant::now()
tokio::time::sleep(std::time::Duration::ZERO)
std::env::var(p)
std::env::vars()
std::env::args()
std::env::current_dir()
std::env::set_current_dir(p)
std::env::current_exe()
std::env::temp_dir()
std::io::stdin()
std::io::pipe()
println!("x")`

func TestClippyRefusesEveryForbiddenCallInAController(t *testing.T) {
	t.Parallel()

	root := standUpTheLayeredCrate(t)
	calls := strings.Split(forbiddenCalls, "\n")

	first, _ := appendTo(t, root, plantedController,
		"#[allow(dead_code, unused_must_use, unreachable_code, deprecated, clippy::diverging_sub_expression, clippy::let_underscore_future, clippy::let_unit_value)]\nfn planted(p: &'static str) {\n    let _ = "+
			strings.Join(calls, ";\n    let _ = ")+";\n}")

	refused := map[int]bool{}

	for _, message := range errorsOfTheEditorCommand(t, root) {
		if message.Message.Code == nil || !slices.Contains([]string{"clippy::disallowed_methods", "clippy::disallowed_types", "clippy::disallowed_macros"}, message.Message.Code.Code) {
			continue
		}

		for _, span := range message.Message.Spans {
			if span.File == plantedController {
				refused[span.First] = true
			}
		}
	}

	for index, call := range calls {
		if !refused[first+2+index] {
			t.Errorf("clippy lets a controller call %s", call)
		}
	}
}
