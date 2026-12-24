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

package clirust

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	cellConfigFile = "forge-dev.yaml"
	cellKind       = "cli"
)

type declaration struct {
	spec  spec
	ports portkinds.CommandPorts
	keys  []configgen.Key
	tool  cellmanifest.Tool
}

func declarationOf(doc []byte, tool, description string) (declaration, error) {
	s, err := parse(doc, tool)
	if err != nil {
		return declaration{}, err
	}

	ports, err := resolvePorts(s)
	if err != nil {
		return declaration{}, err
	}

	if ports.Changes() {
		if err := s.AddStateDir(tool); err != nil {
			return declaration{}, err
		}
	}

	keys, err := s.keys()
	if err != nil {
		return declaration{}, err
	}

	declared, err := manifestTool(s, description, keys, ports)
	if err != nil {
		return declaration{}, err
	}

	return declaration{spec: s, ports: ports, keys: keys, tool: declared}, nil
}

type Declaration struct {
	Tool        cellmanifest.Tool
	Keys        []configgen.Key
	Errors      []controllers.DeclaredError
	Path        string
	Source      []byte
	KeepsRecord bool
	Loader      []configgen.Key
}

func (d Declaration) KeysOf(command cellmanifest.Command) []configgen.Key {
	keys := slices.DeleteFunc(slices.Clone(d.Keys), func(k configgen.Key) bool { return !d.Accepts(command, k.Name) })

	if command.Changes {
		keys = append(keys, configgen.Key{Name: force, Flag: force, Type: configgen.TypeBool})
	}

	return append(keys, d.AddedByTheWiring(command)...)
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
	return cellmanifest.IsPath(d.Tool.Parameters[parameter])
}

func (d Declaration) IsDirectory(parameter string) bool {
	return d.Tool.Parameters[parameter]["format"] == cellmanifest.FormatDirectory
}

func (d Declaration) IsAddedByTheGenerator(parameter string) bool {
	return parameter == stateDir
}

func Read(doc []byte, tool string) (Declaration, error) {
	d, err := declarationOf(doc, tool, "")
	if err != nil {
		return Declaration{}, err
	}

	return Declaration{Tool: d.tool, Keys: d.keys, Errors: d.spec.Errors, Source: doc, KeepsRecord: d.ports.KeepsRecord()}, nil
}

func ReadCell(crateDir, cell string) (Declaration, bool, error) {
	directory := filepath.Join(crateDir, "src", cell)

	body, err := os.ReadFile(filepath.Join(directory, cellConfigFile))
	if err != nil {
		return Declaration{}, false, fmt.Errorf("reading the command cell: %w", err)
	}

	var config struct {
		Name   string `json:"name"`
		Kind   string `json:"kind"`
		Wiring struct {
			SpecPath string `json:"specPath"`
		} `json:"wiring"`
	}
	if err := yaml.Unmarshal(body, &config); err != nil {
		return Declaration{}, false, fmt.Errorf("reading %s of the cell %q: %w", cellConfigFile, cell, err)
	}

	if config.Kind != cellKind || config.Wiring.SpecPath == "" {
		return Declaration{}, false, nil
	}

	if !rustname.IsModuleName(cell) {
		return Declaration{}, false, fmt.Errorf("reading the command cell: %q is no name of a Rust module", cell)
	}

	path := filepath.Join("src", cell, config.Wiring.SpecPath)

	doc, err := os.ReadFile(filepath.Join(crateDir, path))
	if err != nil {
		return Declaration{}, false, fmt.Errorf("reading the commands: %w", err)
	}

	d, err := Read(doc, config.Name)
	if err != nil {
		return Declaration{}, false, fmt.Errorf("reading the commands of %s: %w", path, err)
	}

	d.Path = filepath.ToSlash(path)

	if d.Loader, err = loaderOf(crateDir, config.Name); err != nil {
		return Declaration{}, false, err
	}

	return d, true, nil
}

func loaderOf(crateDir, tool string) ([]configgen.Key, error) {
	doc, err := os.ReadFile(filepath.Join(crateDir, configgen.SpecFile))
	if err != nil {
		return nil, fmt.Errorf("reading the flags that wiring.yaml adds, generate the wiring with hexagonal-rust first: %w", err)
	}

	loader, err := configgen.FromOpenAPI(doc, tool)
	if err != nil {
		return nil, fmt.Errorf("reading the flags in %s: %w", configgen.SpecFile, err)
	}

	return loader.Config, nil
}
