package rustlayers

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/template"
)

const (
	Types      = "types"
	Port       = "port"
	Controller = "controller"
	Adapter    = "adapter"
	Driver     = "driver"
	Main       = "main"
	Config     = "config"

	disallowed = "\n    clippy::disallowed_methods,\n    clippy::disallowed_types,\n    clippy::disallowed_macros"
)

var Pure = []string{Controller, Port, Types}

type Feature struct {
	Name   string
	Enable []string
}

var Features = []Feature{
	{Name: Name(Port), Enable: []string{}},
	{Name: Name(Controller), Enable: []string{Name(Port)}},
	{Name: Name(Adapter), Enable: []string{Name(Port)}},
	{Name: Name(Driver), Enable: []string{Name(Controller)}},
	{Name: Name(Main), Enable: []string{Name(Adapter), Name(Driver)}},
}

var Runs = []string{"", Name(Controller), Name(Adapter), Name(Driver)}

func Name(layer string) string {
	if layer == Config {
		layer = Main
	}

	return "layer-" + layer
}

func CargoFeatures() string {
	lines := "\n[features]\ndefault = [\"" + Name(Main) + "\"]\n"

	for _, feature := range Features {
		quoted := make([]string, 0, len(feature.Enable))
		for _, enabled := range feature.Enable {
			quoted = append(quoted, `"`+enabled+`"`)
		}

		lines += feature.Name + " = [" + strings.Join(quoted, ", ") + "]\n"
	}

	return lines
}

func InUse(crateDir string) (bool, error) {
	manifest := filepath.Join(crateDir, "Cargo.toml")

	content, err := os.ReadFile(manifest)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading %q: %w", manifest, err)
	}

	return strings.Contains(string(content), "\n"+Name(Port)+" = "), nil
}

func Mounts(modules []string) string {
	lines := ""

	for _, module := range modules {
		if module != Types {
			lines += `#[cfg(feature = "` + Name(module) + `")]` + "\n"
		}

		lines += "pub mod " + module + ";\n"
	}

	return lines
}

func Lints(module string) string {
	if slices.Contains(Pure, module) {
		return "#![forbid(\n    unsafe_code," + disallowed + "\n)]"
	}

	return "#![allow(" + disallowed + "\n)]"
}

var TemplateFunctions = template.FuncMap{"mounts": Mounts, "lints": Lints}
