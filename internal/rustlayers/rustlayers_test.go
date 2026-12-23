package rustlayers

import (
	"strings"
	"testing"
)

func TestEveryLayerExceptTheTypesNeedsItsFeature(t *testing.T) {
	want := `#[cfg(feature = "layer-adapter")]
pub mod adapter;
#[cfg(feature = "layer-main")]
pub mod config;
pub mod types;
`
	if got := Mounts([]string{Adapter, Config, Types}); got != want {
		t.Fatalf("the module lines are\n%swant\n%s", got, want)
	}
}

func TestAPureLayerForbidsTheListAndEveryOtherModuleAllowsIt(t *testing.T) {
	const list = "    clippy::disallowed_methods,\n    clippy::disallowed_types,\n    clippy::disallowed_macros\n)]"

	for module, want := range map[string]string{
		Controller: "#![forbid(\n    unsafe_code,\n",
		Port:       "#![forbid(\n    unsafe_code,\n",
		Types:      "#![forbid(\n    unsafe_code,\n",
		Adapter:    "#![allow(\n",
		Driver:     "#![allow(\n",
		Main:       "#![allow(\n",
	} {
		if got := Lints(module); got != want+list {
			t.Errorf("the line of %s is %s", module, got)
		}
	}
}

func TestTheCargoFeaturesTurnEveryLayerOnByDefault(t *testing.T) {
	want := `[features]
default = ["layer-main"]
layer-port = []
layer-controller = ["layer-port"]
layer-adapter = ["layer-port"]
layer-driver = ["layer-controller"]
layer-main = ["layer-adapter", "layer-driver"]
`
	if got := CargoFeatures(); strings.TrimSpace(got) != strings.TrimSpace(want) {
		t.Fatalf("the features are\n%swant\n%s", got, want)
	}
}
