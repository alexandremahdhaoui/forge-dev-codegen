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

package vectorsrust

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const CellConfigFile = "forge-dev.yaml"

type cellConfig struct {
	Layout map[string]interface{} `json:"layout"`
}

type SeededPort struct {
	Trait   string
	Module  string
	Method  string
	Returns string
}

func SeededPortOfCell(crateDir, cell string) (*SeededPort, error) {
	kinds, err := portkinds.Embedded()
	if err != nil {
		return nil, fmt.Errorf("reading the declaration of cell %q: %w", cell, err)
	}

	path := filepath.Join(crateDir, "src", cell, CellConfigFile)

	body, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}

		return nil, fmt.Errorf("reading the declaration of cell %q at %q: %w", cell, path, err)
	}

	var config cellConfig
	if err := yaml.Unmarshal(body, &config); err != nil {
		return nil, fmt.Errorf("reading the declaration of cell %q at %q: %w", cell, path, err)
	}

	ports, err := layoutports.Read(config.Layout)
	if err != nil {
		return nil, fmt.Errorf("reading the declaration of cell %q at %q: %w", cell, path, err)
	}

	seeded := []*SeededPort{}

	for _, port := range ports {
		method, takesASeed := kinds.SeededMethodOf(port.Kind)
		if !takesASeed {
			continue
		}

		seeded = append(seeded, &SeededPort{
			Trait:   port.Name,
			Module:  cell + "::port::" + rustname.Snake(port.Name),
			Method:  method.Name,
			Returns: method.Answers,
		})
	}

	if len(seeded) == 0 {
		return nil, nil
	}

	if len(seeded) > 1 {
		return nil, fmt.Errorf(
			"reading the declaration of cell %q: it declares %d ports of the kinds %s and a seed drives one port, give the cell one such port",
			cell, len(seeded), strings.Join(kinds.Seeded().Names(), ", "),
		)
	}

	return seeded[0], nil
}
