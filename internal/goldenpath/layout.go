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

	CommandsOfRust = DriverDirectory + "/cli"
	CommandsOfGo   = GoDriverDirectory + "/clidriver"

	AnyName = "NAME"
)

var Directories = []Directory{
	{Path: AdapterDirectory, Holds: "one generated file for each adapter of a port kind"},
	{Path: AdapterDirectory + "/" + AnyName, Holds: "a generated client, or the concrete functions of one adapter"},
	{Path: BinDirectory, Holds: "the generated main"},
	{Path: ConfigDirectory, Holds: "the generated config loader"},
	{Path: ControllerDirectory, Holds: "the controllers of controllers.yaml"},
	{Path: DriverDirectory, Holds: "one directory for each driver"},
	{Path: CommandsOfRust, Holds: "the commands of a program"},
	{Path: DriverDirectory + "/grpc", Holds: "a gRPC server"},
	{Path: DriverDirectory + "/lsp", Holds: "a language server"},
	{Path: DriverDirectory + "/rest", Holds: "a REST server"},
	{Path: DriverDirectory + "/timer", Holds: "the calls that a clock starts"},
	{Path: DriverDirectory + "/tui", Holds: "a terminal interface"},
	{Path: DriverDirectory + "/udp", Holds: "a UDP server"},
	{Path: DriverDirectory + "/" + AnyName, Holds: "a driver written by a person, for an input that no generator covers"},
	{Path: PortDirectory, Holds: "the traits that adapters implement"},
	{Path: TypesDirectory, Holds: "plain data"},
	{Path: UtilDirectory, Holds: "pure functions for several places"},
}

var SpecFiles = []string{
	"controllers.yaml",
	"wiring.yaml",
	CommandsOfRust + "/cli.yaml",
	DriverDirectory + "/lsp/lsp.yaml",
	DriverDirectory + "/timer/timers.yaml",
	DriverDirectory + "/tui/tui.yaml",
	"e2e/cases.yaml",
}

func DirectoryFault(directory string) string {
	if !strings.HasPrefix(directory, "src/") || isDirectoryOfTheLayout(directory) {
		return ""
	}

	parent, name := path.Dir(directory), path.Base(directory)
	fault := directory + " is not a directory of the layout, "

	if parent != "src" && isListed("src/"+name) {
		return fault + "move its files to src/" + name
	}

	for parent != "src" && !isDirectoryOfTheLayout(parent) {
		parent = path.Dir(parent)
	}

	if parent != "src" {
		return fault + "move its files to " + parent
	}

	if driver := DriverDirectory + "/" + name; isListed(driver) {
		return fault + "move its files to " + driver
	}

	return fault + "move each file to its layer, src holds only " + inWords(layerNames())
}

func isDirectoryOfTheLayout(directory string) bool {
	parent := path.Dir(directory)

	return isListed(directory) ||
		strings.HasPrefix(directory, BinDirectory+"/") ||
		isListed(parent+"/"+AnyName) && !isListed("src/"+path.Base(directory))
}

func isListed(directory string) bool {
	return slices.ContainsFunc(Directories, func(allowed Directory) bool { return allowed.Path == directory })
}

func layerNames() []string {
	var names []string

	for _, allowed := range Directories {
		if path.Dir(allowed.Path) == "src" {
			names = append(names, path.Base(allowed.Path))
		}
	}

	return names
}

func inWords(names []string) string {
	last := len(names) - 1

	return strings.Join(names[:last], ", ") + " and " + names[last]
}

func SpecFileFault(file string) string { return faultOfASpecFile(file, SpecFiles, "Cargo.toml") }

func faultOfASpecFile(file string, places []string, manifest string) string {
	at := slices.IndexFunc(places, func(place string) bool { return path.Base(place) == path.Base(file) })
	if at == -1 || places[at] == file {
		return ""
	}

	place := places[at]
	if path.Dir(place) == "." {
		place += " beside " + manifest
	}

	return fmt.Sprintf("%s is in the wrong place, move the file to %s", file, place)
}
