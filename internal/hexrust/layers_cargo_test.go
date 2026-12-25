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
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layercheck"
)

const plantedController = "src/controller/friend_controller.rs"

var fileOfLayer = map[string]string{
	"util":       "src/util/first_line.rs",
	"types":      "src/types/zz_generated_subject.rs",
	"port":       "src/port/zz_generated_chat_store.rs",
	"controller": plantedController,
	"adapter":    "src/adapter/zz_generated_chat_sqlite.rs",
	"driver":     "src/driver/lines/mod.rs",
	handDriver:   "src/driver/tray/mod.rs",
	handAdapter:  "src/adapter/identity_client/hand_adapter.rs",
}

const (
	handDriver  = "hand written driver"
	handAdapter = "hand written adapter"
)

const heldAdapterPort = "pub struct PlantedN {\n    pub store: std::sync::Arc<dyn crate::port::chat_store::ChatStore + Send + Sync>,\n}"

type layerItem struct{ layer, path string }

var itemOfLayer = map[string]layerItem{
	"types":      {"types", "subject::Subject"},
	"port":       {"port", "chat_store::ChatStoreError"},
	"controller": {"controller", "FriendControllerImpl"},
	"adapter":    {"adapter", "chat_sqlite::ChatSqliteStore"},
	"driver":     {"driver", "tray::TrayDriver"},
	"config":     {"config", "SocialConfig"},
}

var forbiddenUses = [][2]string{
	{"util", "types"},
	{"util", "port"},
	{"util", "controller"},
	{"util", "adapter"},
	{"util", "driver"},
	{"driver", "driver"},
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
	"a use line":              "use crate::LAYER::ITEM as PlantedN;\nfn planted_N(_: Option<PlantedN>) {}",
	"a path in a function":    "fn planted_N() {\n    let _: Option<crate::LAYER::ITEM> = None;\n}",
	"a super path":            "fn planted_N() {\n    let _: Option<UP::LAYER::ITEM> = None;\n}",
	"a grouped use":           "use crate::{LAYER::ITEM as PlantedN};\nfn planted_N(_: Option<PlantedN>) {}",
	"a use on many lines":     "use crate::{\n    LAYER::ITEM as PlantedN,\n};\nfn planted_N(_: Option<PlantedN>) {}",
	"a renamed crate":         "use crate as base_N;\nfn planted_N(_: Option<base_N::LAYER::ITEM>) {}",
	"a glob import":           "mod planted_N {\n    use super::UP::*;\n    fn planted(_: Option<LAYER::ITEM>) {}\n}",
	"a type alias":            "type PlantedN = crate::LAYER::ITEM;",
	"a macro":                 "macro_rules! planted_N {\n    ($layer:ident) => {\n        crate::$layer::ITEM\n    };\n}\nfn planted_N(_: Option<planted_N!(LAYER)>) {}",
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
				file, text = "src/lib.rs", "pub use crate::LAYER::ITEM as PlantedN;"
			}

			up := "super::super"
			if use[0] == handAdapter {
				up = "super::super::super"
			}

			text = strings.NewReplacer(
				"LAYER", item.layer, "ITEM", item.path, "UP", up,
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

	root := copyOfTheProgram(t)
	generateInto(t, root, cellsOfTheProgram...)

	change(t, root, "Cargo.toml", `dep:subtle"]`, `dep:subtle", "dep:reqwest", "dep:tokio"]`)
	change(t, root, "Cargo.toml", "\nrusqlite = ", "\nchrono = \"0.4\"\nreqwest = { version = \"0.13\", default-features = false, optional = true }\ngetrandom = \"0.4\"\nrand = \"0.10\"\nuuid = { version = \"1\", features = [\"v4\", \"v7\"] }\nrusqlite = ")
	writeUnder(t, root)(fileOfLayer[handAdapter], "pub struct HandAdapter;\n")
	appendTo(t, root, "src/adapter/identity_client/mod.rs", "pub mod hand_adapter;")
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
