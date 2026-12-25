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
	"fmt"
	"slices"
	"strings"
	"text/template"
)

const (
	Util       = "util"
	Types      = "types"
	Port       = "port"
	Controller = "controller"
	Adapter    = "adapter"
	Driver     = "driver"
	Main       = "main"
	Config     = "config"
	Vectors    = "vectors"

	ControllerPort = "controller-port"

	disallowed = "\n    clippy::disallowed_methods,\n    clippy::disallowed_types,\n    clippy::disallowed_macros"
)

var Pure = []string{Controller, Port, Types, Util}

var withInputAndOutput = []string{Adapter, Driver, Main, Config, Vectors}

type Feature struct {
	Name   string
	Enable []string
}

var Features = []Feature{
	{Name: Name(Types), Enable: []string{}},
	{Name: Name(Port), Enable: []string{Name(Types)}},
	{Name: Name(ControllerPort), Enable: []string{Name(Types)}},
	{Name: Name(Controller), Enable: []string{Name(Port), Name(ControllerPort)}},
	{Name: Name(Adapter), Enable: []string{Name(Port)}},
	{Name: Name(Driver), Enable: []string{Name(ControllerPort)}},
	{Name: Name(Main), Enable: []string{Name(Adapter), Name(Controller), Name(Driver)}},
}

var Runs = []string{"", Name(Types), Name(Controller), Name(Adapter), Name(Driver)}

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

func Mounts(modules []string) string {
	lines := ""

	for _, module := range modules {
		switch module {
		case Util:
		case Controller:
			lines += behind(ControllerPort)
		default:
			lines += behind(module)
		}

		lines += "pub mod " + module + ";\n"
	}

	return lines
}

func Implementation(layer string) string {
	if layer != Controller {
		return ""
	}

	return behind(Controller)
}

func behind(layer string) string {
	return `#[cfg(feature = "` + Name(layer) + `")]` + "\n"
}

func Lints(module string) (string, error) {
	if slices.Contains(Pure, module) {
		return "#![forbid(\n    unsafe_code," + disallowed + "\n)]", nil
	}

	if slices.Contains(withInputAndOutput, module) {
		return "#![allow(" + disallowed + "\n)]", nil
	}

	return "", fmt.Errorf("the module %q is no layer, the lints know %s", module, strings.Join(slices.Concat(Pure, withInputAndOutput), ", "))
}

var TemplateFunctions = template.FuncMap{"mounts": Mounts, "lints": Lints, "implementation": Implementation}
