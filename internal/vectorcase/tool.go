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

package vectorcase

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
)

const commandCell = "cli"

type Place struct {
	Name     string
	Variable string
}

var variablesOfTheSystem = []string{"LOGNAME", "USER"}

func ToolOf(crateDir string) (commands.Declaration, error) {
	tool, declared, err := commands.ReadCell(crateDir, commandCell)
	if err != nil {
		return commands.Declaration{}, err
	}

	if !declared {
		return commands.Declaration{}, fmt.Errorf("reading the driver for commands: %s/%s declares no commands, its forge-dev.yaml needs kind: cli and wiring.specPath", goldenpath.DriverDirectory, commandCell)
	}

	return tool, nil
}

func ToolOfAStage(crateDir string) (commands.Declaration, error) {
	if _, err := os.Stat(filepath.Join(crateDir, goldenpath.DriverDirectory, commandCell)); errors.Is(err, fs.ErrNotExist) {
		return commands.Declaration{}, nil
	}

	return ToolOf(crateDir)
}

func PlacesOf(tool commands.Declaration) (places []Place, stateDir string) {
	for _, key := range tool.Keys {
		if !tool.IsPlace(key.Name) {
			continue
		}

		if tool.IsAddedByTheGenerator(key.Name) {
			stateDir = key.Name
		}

		places = append(places, Place{Name: key.Name, Variable: key.Env})
	}

	return places, stateDir
}

func UndeclaredBy(tool commands.Declaration) []string {
	return slices.DeleteFunc(slices.Clone(variablesOfTheSystem), func(name string) bool {
		return slices.ContainsFunc(tool.Loader, func(k configgen.Key) bool { return k.Env == name })
	})
}
