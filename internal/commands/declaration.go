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

package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	cellConfigFile    = "forge-dev.yaml"
	cellKind          = "cli"
	fileOfTheCommands = "cli.yaml"

	shortFlagOfTheFormat = "o"
)

type declaration struct {
	spec  spec
	own   []string
	ports portkinds.CommandPorts
	keys  []configgen.Key
	tool  cellmanifest.Tool
}

func declarationOf(doc []byte, tool, description string, program controllers.Spec) (declaration, error) {
	s, wrong := parse(doc, tool, program)
	if !s.listsAreRight {
		return declaration{}, wrong
	}

	d := declaration{own: sortedNames(s.Properties)}

	var err error
	if d.keys, err = s.keysBeside(program); err != nil {
		return declaration{}, errors.Join(wrong, err)
	}

	general, err := s.addGeneral(d.keys, d.own)
	mistakes := []error{wrong, err, s.checkShortFlags(general, d.own)}

	for _, c := range s.Commands {
		if c.Preview == "" && !c.isWrong {
			mistakes = append(mistakes, inCommand(c.Name, s.checkInput(c, d.keys, program), "calls"))
		}
	}

	if err := errors.Join(mistakes...); err != nil {
		return declaration{}, err
	}

	if d.ports, err = program.Functions(tool); err != nil {
		return declaration{}, err
	}

	d.tool = toolOf(s, description, d.keys, general, d.ports, program)
	d.spec = s

	return d, nil
}

func OfCell(doc []byte, tool, description string, program controllers.Spec) ([]Command, cellmanifest.Tool, error) {
	d, err := declarationOf(doc, tool, description, program)
	if err != nil {
		return nil, cellmanifest.Tool{}, err
	}

	return d.spec.Commands, withoutSettings(d.tool, d.own), nil
}

type Declaration struct {
	Tool        cellmanifest.Tool
	Keys        []configgen.Key
	Program     controllers.Spec
	Path        string
	Source      []byte
	KeepsRecord bool
	Loader      []configgen.Key

	ports           portkinds.CommandPorts
	spec            spec
	pathsOfAdapters map[string]string
}

func (d Declaration) ExitCodeWhenPrinted(command string) int {
	declared, _ := d.spec.commandNamed(command)

	return declared.ExitCode
}

func (d Declaration) AnswersItsExitCode(command string) bool {
	declared, _ := d.spec.commandNamed(command)

	return declared.ExitCodeOf != nil
}

func (d Declaration) KeysOf(command cellmanifest.Command) []configgen.Key {
	keys := slices.DeleteFunc(slices.Clone(d.Keys), func(k configgen.Key) bool { return !d.Accepts(command, k.Name) })

	if command.Changes || command.Force != "" {
		keys = append(keys, wire.Force().Key)
	}

	if command.Formatting != nil {
		keys = append(keys, KeyOfTheFormat(*command.Formatting))
	}

	return append(keys, d.AddedByTheWiring(command)...)
}

func (d Declaration) WithTheLongName(words []string, keys []configgen.Key) []string {
	if len(words[0]) < len("-f") {
		return words
	}

	letter, value := words[0][1:2], words[0][2:]
	at := slices.IndexFunc(keys, func(k configgen.Key) bool { return d.shortFlagOf(k.Name) == letter })

	switch {
	case words[0][0] != '-' || at == -1:
		return words
	case value == "":
		return append([]string{"--" + keys[at].Flag}, words[1:]...)
	case keys[at].Type == configgen.TypeBool && value[0] != '=':
		return append([]string{"--" + keys[at].Flag, "-" + value}, words[1:]...)
	default:
		return append([]string{"--" + keys[at].Flag + "=" + strings.TrimPrefix(value, "=")}, words[1:]...)
	}
}

func (d Declaration) shortFlagOf(parameter string) string {
	property, declared := d.Tool.Parameters[parameter]
	if !declared && parameter == cellmanifest.OutputFlag {
		return shortFlagOfTheFormat
	}

	letter, _ := property[cellmanifest.ShortFlag].(string)

	return letter
}

func (d Declaration) ControllerOf(command cellmanifest.Command) controllers.Controller {
	controller, _, _ := d.Program.Call(command.Calls)

	return controller
}

func (d Declaration) SettingsOf(command cellmanifest.Command) []string {
	return d.Program.SettingsReadBy(d.ControllerOf(command), d.ports, d.Keys)
}

func (d Declaration) Accepts(command cellmanifest.Command, parameter string) bool {
	return d.IsGeneral(parameter) || slices.Contains(command.Parameters, parameter)
}

func (d Declaration) IsGeneral(parameter string) bool {
	return slices.Contains(d.Tool.General, parameter)
}

func (d Declaration) AddedByTheWiring(command cellmanifest.Command) []configgen.Key {
	return slices.DeleteFunc(slices.Clone(d.Loader), func(k configgen.Key) bool {
		_, own := d.Tool.Parameters[k.Name]

		return own || !slices.Contains(k.Commands, command.Name)
	})
}

func (d Declaration) IsPlace(parameter string) bool {
	return cellmanifest.IsPath(d.Tool.Parameters[parameter]) || d.pathsOfAdapters[parameter] != ""
}

func (d Declaration) IsDirectory(parameter string) bool {
	return d.Tool.Parameters[parameter]["format"] == cellmanifest.FormatDirectory || d.pathsOfAdapters[parameter] == cellmanifest.FormatDirectory
}

func (d Declaration) IsAddedByTheGenerator(parameter string) bool {
	return parameter == stateDir
}

func Read(doc []byte, tool string, program controllers.Spec) (Declaration, error) {
	d, err := declarationOf(doc, tool, "", program)
	if err != nil {
		return Declaration{}, err
	}

	return Declaration{Tool: d.tool, Keys: d.keys, Program: program, Source: doc, KeepsRecord: d.ports.KeepsRecord(), ports: d.ports, spec: d.spec}, nil
}

func ReadCell(crateDir, place string) (Declaration, bool, error) {
	directory := filepath.Join(crateDir, place)

	body, err := os.ReadFile(filepath.Join(directory, cellConfigFile))
	if err != nil {
		return Declaration{}, false, fmt.Errorf("reading the driver for commands: %w", err)
	}

	var config struct {
		Name   string `json:"name"`
		Kind   string `json:"kind"`
		Wiring struct {
			SpecPath string `json:"specPath"`
		} `json:"wiring"`
		Layout struct {
			Commands any `json:"commands"`
		} `json:"layout"`
	}
	if err := yaml12.Decode(body, &config); err != nil {
		return Declaration{}, false, fmt.Errorf("reading %s/%s: %w", place, cellConfigFile, err)
	}

	if config.Kind != cellKind || config.Wiring.SpecPath == "" && config.Layout.Commands != nil {
		return Declaration{}, false, nil
	}

	if fault := goldenpath.DirectoryFault(place); fault != "" {
		return Declaration{}, false, fmt.Errorf("reading the driver for commands: %s", fault)
	}

	language := controllers.Rust
	if place == goldenpath.CommandsOfGo {
		language = controllers.Go
	}

	program, err := language.Read(crateDir)
	if err != nil {
		return Declaration{}, false, err
	}

	path, doc := filepath.Join(place, cellConfigFile), []byte(nil)

	if config.Wiring.SpecPath == "" {
		err = RefuseUnusedFile(directory)
	} else {
		path = filepath.Join(place, config.Wiring.SpecPath)
		doc, err = os.ReadFile(filepath.Join(crateDir, path))
	}

	if err != nil {
		return Declaration{}, false, fmt.Errorf("reading the commands: %w", err)
	}

	if config.Wiring.SpecPath != "" && len(doc) == 0 {
		return Declaration{}, false, fmt.Errorf("reading the commands: %s is empty, declare a command in the file, or delete the file and the key wiring", path)
	}

	d, err := Read(doc, config.Name, program)
	if err != nil {
		return Declaration{}, false, fmt.Errorf("reading the commands of %s: %w", path, err)
	}

	d.Path = filepath.ToSlash(path)

	if d.Loader, err = loaderOf(crateDir, config.Name); err != nil {
		return Declaration{}, false, err
	}

	d.takeTheVariablesOfTheLoader()

	d.pathsOfAdapters = program.PathsOfAdapters()

	for _, key := range d.Loader {
		if d.pathsOfAdapters[key.Name] != "" {
			d.Keys = append(d.Keys, key)
		}
	}

	added, err := commandsOfDrivers(crateDir)

	for _, command := range added {
		if _, isDeclared := d.Tool.Command(command.Name); !isDeclared {
			d.Tool.Commands = append(d.Tool.Commands, command)
		}
	}

	return d, true, err
}

func (d Declaration) takeTheVariablesOfTheLoader() {
	for i, key := range d.Keys {
		at := slices.IndexFunc(d.Loader, func(k configgen.Key) bool { return k.Name == key.Name })
		if at != -1 {
			d.Keys[i].Env = d.Loader[at].Env
		}
	}
}

func RefuseUnusedFile(directory string) error {
	if _, err := os.Stat(filepath.Join(directory, fileOfTheCommands)); err != nil {
		return nil
	}

	return fmt.Errorf("%s stands in the cell and gives no command, name the file in wiring.specPath and declare a command in it, or delete the file", fileOfTheCommands)
}

func commandsOfDrivers(crateDir string) ([]cellmanifest.Command, error) {
	manifests, err := filepath.Glob(filepath.Join(crateDir, goldenpath.DriverDirectory, "*", cellmanifest.FileName))
	if err != nil {
		return nil, fmt.Errorf("listing the drivers of %q: %w", crateDir, err)
	}

	commands := []cellmanifest.Command{}

	for _, path := range manifests {
		manifest, err := cellmanifest.Read(path)
		if err != nil {
			return nil, err
		}

		for _, driver := range manifest.Provides.Drivers {
			if driver.Command != "" {
				commands = append(commands,
					cellmanifest.Command{Name: driver.Command},
					cellmanifest.Command{Name: cellmanifest.CommandLint, Arguments: []string{cellmanifest.ProjectDir}})
			}

			if driver.Screen != nil {
				commands = append(commands, cellmanifest.Command{Name: driver.Screen.Command})
			}
		}
	}

	return commands, nil
}

func loaderOf(crateDir, tool string) ([]configgen.Key, error) {
	doc, err := os.ReadFile(filepath.Join(crateDir, configgen.SpecFile))
	if err != nil {
		return nil, fmt.Errorf("reading the flags that wiring.yaml adds, generate the wiring with hexagonal-rust or hexagonal-go first: %w", err)
	}

	loader, err := configgen.FromOpenAPI(doc, tool)
	if err != nil {
		return nil, fmt.Errorf("reading the flags in %s: %w", configgen.SpecFile, err)
	}

	return loader.Config, nil
}
