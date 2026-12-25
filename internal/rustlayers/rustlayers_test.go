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

package rustlayers

import (
	"strings"
	"testing"
)

func TestEveryLayerExceptUtilNeedsItsFeature(t *testing.T) {
	want := `#[cfg(feature = "layer-adapter")]
pub mod adapter;
#[cfg(feature = "layer-main")]
pub mod config;
#[cfg(feature = "layer-controller-port")]
pub mod controller;
#[cfg(feature = "layer-types")]
pub mod types;
pub mod util;
`
	if got := Mounts([]string{Adapter, Config, Controller, Types, Util}); got != want {
		t.Fatalf("the module lines are\n%swant\n%s", got, want)
	}
}

func TestAPureLayerForbidsTheListAndEveryOtherKnownModuleAllowsIt(t *testing.T) {
	const list = "    clippy::disallowed_methods,\n    clippy::disallowed_types,\n    clippy::disallowed_macros\n)]"

	for module, want := range map[string]string{
		Controller: "#![forbid(\n    unsafe_code,\n",
		Port:       "#![forbid(\n    unsafe_code,\n",
		Types:      "#![forbid(\n    unsafe_code,\n",
		Util:       "#![forbid(\n    unsafe_code,\n",
		Adapter:    "#![allow(\n",
		Driver:     "#![allow(\n",
		Main:       "#![allow(\n",
		Config:     "#![allow(\n",
		Vectors:    "#![allow(\n",
	} {
		if got, err := Lints(module); err != nil || got != want+list {
			t.Errorf("the line of %s is %s, error %v", module, got, err)
		}
	}
}

func TestAModuleThatIsNoLayerIsRefusedByName(t *testing.T) {
	got, err := Lints("controllers")
	if got != "" || err == nil || err.Error() != `the module "controllers" is no layer, the lints know controller, port, types, util, adapter, driver, main, config, vectors` {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestTheCargoFeaturesTurnEveryLayerOnByDefault(t *testing.T) {
	want := `[features]
default = ["layer-main"]
layer-types = []
layer-port = ["layer-types"]
layer-controller-port = ["layer-types"]
layer-controller = ["layer-port", "layer-controller-port"]
layer-adapter = ["layer-port"]
layer-driver = ["layer-controller-port"]
layer-main = ["layer-adapter", "layer-controller", "layer-driver"]
`
	if got := CargoFeatures(); strings.TrimSpace(got) != strings.TrimSpace(want) {
		t.Fatalf("the features are\n%swant\n%s", got, want)
	}
}

func TestOnlyTheImplementationInsideTheControllerDirectoryNeedsTheControllerFeature(t *testing.T) {
	const line = "#[cfg(feature = \"layer-controller\")]\n"

	for layer, want := range map[string]string{Controller: line, Adapter: "", Driver: "", Port: "", Types: ""} {
		if got := Implementation(layer); got != want {
			t.Errorf("the line of an implementation in %s is %q, want %q", layer, got, want)
		}
	}
}
