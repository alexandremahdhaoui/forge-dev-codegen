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

package configgen

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type Loader struct {
	Name     string
	Doc      string
	Config   []Key
	Resolved []Key
}

func (b Binary) Loaders() []Loader {
	if len(b.Commands) == 0 {
		return []Loader{{Name: b.Name, Doc: b.Name, Config: b.Config, Resolved: b.Resolved}}
	}

	loaders := make([]Loader, 0, len(b.Commands))

	for _, command := range b.Commands {
		loaders = append(loaders, Loader{
			Name:     b.Name + "-" + command,
			Doc:      "the command " + command + " of " + b.Name,
			Config:   keysOf(command, b.Config),
			Resolved: keysOf(command, b.Resolved),
		})
	}

	return loaders
}

func keysOf(command string, all []Key) []Key {
	keys := slices.DeleteFunc(slices.Clone(all), func(k Key) bool { return !slices.Contains(k.Commands, command) })

	for i := range keys {
		keys[i].Argument = slices.Contains(keys[i].ArgumentOf, command)
	}

	return keys
}

func Closure(keys []Key, wanted []string) []string {
	queue := slices.Clone(wanted)

	for _, key := range keys {
		if key.ConfigFile {
			queue = append(queue, key.Name)
		}
	}

	names := []string{}

	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]

		if slices.Contains(names, name) {
			continue
		}

		names = append(names, name)
		key, _ := find(keys, name)
		queue = append(queue, key.needs()...)
	}

	slices.Sort(names)

	return names
}

func checkCommands(b Binary) error {
	taken := map[string]string{}

	for _, command := range b.Commands {
		pascal := rustname.Pascal(command)
		if !rustname.IsPascalIdent(pascal) {
			return fmt.Errorf("reading the Spec schema: x-commands names %q, a command is a name of letters, digits and dashes", command)
		}

		if earlier, known := taken[pascal]; known {
			return fmt.Errorf("reading the Spec schema: the commands %q and %q give one name", earlier, command)
		}

		taken[pascal] = command
	}

	for _, key := range b.Config {
		if err := checkCommandsOf(key, b); err != nil {
			return fmt.Errorf("mapping key %q: %w", key.Name, err)
		}
	}

	return nil
}

func checkCommandsOf(key Key, b Binary) error {
	if (len(key.Commands) == 0) != (len(b.Commands) == 0) {
		return fmt.Errorf("the Spec schema and each of its keys name x-commands together, or none of them does")
	}

	for _, command := range key.ArgumentOf {
		if !slices.Contains(key.Commands, command) {
			return fmt.Errorf("x-argument-of names %q, the commands that read the key are %s", command, cmp.Or(strings.Join(key.Commands, ", "), "none"))
		}
	}

	needed := key.needs()

	if file := slices.IndexFunc(b.Config, func(k Key) bool { return k.ConfigFile }); file != -1 && key.InFile {
		needed = append(needed, b.Config[file].Name)
	}

	for _, command := range key.Commands {
		if !slices.Contains(b.Commands, command) {
			return fmt.Errorf("x-commands names %q, the commands are %s", command, strings.Join(b.Commands, ", "))
		}

		for _, name := range needed {
			if other, _ := find(b.Config, name); !slices.Contains(other.Commands, command) {
				return fmt.Errorf("the command %s reads it without %q, which it depends on", command, name)
			}
		}
	}

	return nil
}
