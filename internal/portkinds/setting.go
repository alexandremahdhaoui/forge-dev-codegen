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

package portkinds

import (
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const settingOfTheProgram = "setting"

type givenSetting struct {
	Name string
	Rust string
	Copy bool

	read string
}

func (g givenSetting) expr() string { return "config." + rustname.RustIdent(g.Name) + g.read }

func givenBy(p Parameter) (givenSetting, error) {
	switch {
	case p.Format == cellmanifest.FormatDirectory || p.Format == cellmanifest.FormatProgram:
		return givenSetting{}, fmt.Errorf("which is the path of a %s, a kind with a function such as readFile reads a path", p.Format)
	case p.Enum:
		return givenSetting{Name: p.Name, Rust: "String", read: ".as_str().to_string()"}, nil
	case p.Type == "integer" || p.Format == cellmanifest.FormatDuration:
		return givenSetting{Name: p.Name, Rust: "i64", Copy: true}, nil
	case p.Type == "boolean":
		return givenSetting{Name: p.Name, Rust: "bool", Copy: true}, nil
	case p.Type == "string":
		return givenSetting{Name: p.Name, Rust: "String", read: ".clone()"}, nil
	default:
		return givenSetting{}, fmt.Errorf("which is of type %s, a port answers a string, an integer or a boolean", p.Type)
	}
}

func (k Kind) settingsOf(names map[string]interface{}, program []Parameter) (map[string]givenSetting, error) {
	given := map[string]givenSetting{}

	for _, setting := range sortedKeys(k.Settings) {
		if k.Settings[setting].Type != settingOfTheProgram {
			continue
		}

		name, _ := names[setting].(string)
		if name == "" {
			return nil, fmt.Errorf("names no %s in its spec, %s is the name of an entry below settings", setting, setting)
		}

		held, err := settingNamed(name, program)
		if err != nil {
			return nil, fmt.Errorf("names %s %q, %w", setting, name, err)
		}

		given[setting] = held
	}

	return given, nil
}

func settingNamed(name string, program []Parameter) (givenSetting, error) {
	declared := make([]string, 0, len(program))

	for _, p := range program {
		if p.Name == name {
			return givenBy(p)
		}

		declared = append(declared, p.Name)
	}

	return givenSetting{}, fmt.Errorf("which is not an entry below settings, the entries are %s", list(declared))
}

func (p Port) SettingNames() []string {
	names := make([]string, 0, len(p.settings))
	for _, setting := range sortedKeys(p.settings) {
		names = append(names, p.settings[setting].Name)
	}

	return names
}
