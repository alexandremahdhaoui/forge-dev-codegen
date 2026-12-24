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

package goldenpath

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

type Directory struct {
	Path  string
	Holds string
}

const (
	AdapterDirectory    = "src/adapter"
	BinDirectory        = "src/bin"
	ConfigDirectory     = "src/config"
	ControllerDirectory = "src/controller"
	DriverDirectory     = "src/driver"
	PortDirectory       = "src/port"
	TypesDirectory      = "src/types"
	UtilDirectory       = "src/util"

	AnyName = "NAME"
)

var Directories = []Directory{
	{Path: AdapterDirectory, Holds: "one generated file for each adapter of a port kind"},
	{Path: AdapterDirectory + "/" + AnyName, Holds: "a generated client, or the concrete functions of one adapter"},
	{Path: BinDirectory, Holds: "the generated main"},
	{Path: ConfigDirectory, Holds: "the generated config loader"},
	{Path: ControllerDirectory, Holds: "the controllers of controllers.yaml"},
	{Path: DriverDirectory, Holds: "one directory for each driver"},
	{Path: DriverDirectory + "/cli", Holds: "the commands of a program"},
	{Path: DriverDirectory + "/grpc", Holds: "a gRPC server"},
	{Path: DriverDirectory + "/lsp", Holds: "a language server"},
	{Path: DriverDirectory + "/rest", Holds: "a REST server"},
	{Path: DriverDirectory + "/timer", Holds: "the calls that a clock starts"},
	{Path: DriverDirectory + "/tui", Holds: "a terminal interface"},
	{Path: DriverDirectory + "/udp", Holds: "a UDP server"},
	{Path: PortDirectory, Holds: "the traits that adapters implement"},
	{Path: TypesDirectory, Holds: "plain data"},
	{Path: UtilDirectory, Holds: "pure functions for several places"},
}

var SpecFiles = []string{
	"controllers.yaml",
	"wiring.yaml",
	DriverDirectory + "/cli/cli.yaml",
	DriverDirectory + "/lsp/lsp.yaml",
	DriverDirectory + "/timer/timers.yaml",
	DriverDirectory + "/tui/tui.yaml",
	"e2e/cases.yaml",
}

func DirectoryFault(directory string) string {
	if isDirectoryOfTheLayout(directory) {
		return ""
	}

	parent, name := path.Split(directory)
	parent = strings.TrimSuffix(parent, "/")
	fault := directory + " is not a directory of the layout, "

	if moved := DriverDirectory + "/" + name; parent == "src" && isDirectoryOfTheLayout(moved) {
		return fault + "move its files to " + moved
	}

	if layer := "src/" + name; parent != "src" && parent != DriverDirectory && isDirectoryOfTheLayout(layer) {
		return fault + "move its files to " + layer
	}

	for parent != "src" && parent != DriverDirectory && !isDirectoryOfTheLayout(parent) && parent != "." {
		parent = path.Dir(parent)
	}

	if parent == "src" || parent == DriverDirectory {
		return fault + parent + " holds only " + inWords(namesIn(parent))
	}

	return fault + "move its files to " + parent
}

func isDirectoryOfTheLayout(directory string) bool {
	return strings.HasPrefix(directory, BinDirectory+"/") || slices.ContainsFunc(Directories, func(allowed Directory) bool {
		return allowed.Path == directory || path.Base(allowed.Path) == AnyName && path.Dir(allowed.Path) == path.Dir(directory)
	})
}

func namesIn(parent string) []string {
	var names []string

	for _, allowed := range Directories {
		if path.Dir(allowed.Path) == parent {
			names = append(names, path.Base(allowed.Path))
		}
	}

	return names
}

func inWords(names []string) string {
	last := len(names) - 1

	return strings.Join(names[:last], ", ") + " and " + names[last]
}

func SpecFileFault(file string) string {
	at := slices.IndexFunc(SpecFiles, func(place string) bool { return path.Base(place) == path.Base(file) })
	if at == -1 || SpecFiles[at] == file {
		return ""
	}

	place := SpecFiles[at]
	if path.Dir(place) == "." {
		place += " beside Cargo.toml"
	}

	return fmt.Sprintf("%s is in the wrong place, move the file to %s", file, place)
}
