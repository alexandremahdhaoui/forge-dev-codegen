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
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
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
		return []Loader{{Name: b.Name, Doc: b.Name, Config: keysOf("", b.Config), Resolved: keysOf("", b.Resolved)}}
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

func (l Loader) Fields() []Key {
	return slices.DeleteFunc(slices.Clone(l.Config), func(k Key) bool { return k.Spare })
}

func (l Loader) ReadsFile() bool {
	return slices.ContainsFunc(l.Fields(), func(k Key) bool { return k.InFile })
}

func keysOf(command string, all []Key) []Key {
	keys := []Key{}

	for _, key := range all {
		uses := slices.Contains(key.Commands, command)

		if command != "" && !uses && !key.General {
			continue
		}

		key.Spare = key.General && !uses
		key.Argument = slices.Contains(key.ArgumentOf, command)
		keys = append(keys, key)
	}

	for i := range keys {
		for _, name := range keys[i].References() {
			if needed, _ := find(keys, name); needed.Spare && (needed.Required || needed.Default != "") {
				keys[i].Lacks = append(keys[i].Lacks, needed)
			}
		}
	}

	return keys
}

func Closure(keys []Key, wanted []string) []string {
	queue := slices.Clone(wanted)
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

func ClosureOfACommand(keys []Key, wanted []string) []string {
	locating := []string{}

	for _, key := range keys {
		if key.ConfigFile {
			locating = Closure(keys, []string{key.Name})
		}
	}

	return slices.DeleteFunc(Closure(keys, wanted), func(name string) bool {
		return slices.Contains(locating, name) && !slices.Contains(wanted, name)
	})
}

func checkCommandNames(commands []string) error {
	taken := map[string]string{}

	for i, command := range commands {
		pascal := rustname.Pascal(command)
		if !rustname.IsPascalIdent(pascal) {
			return refusal.At(fmt.Errorf("reading the Spec schema: x-commands names %q, a command is a name of letters, digits and dashes", command), i)
		}

		if earlier, known := taken[pascal]; known {
			return refusal.At(fmt.Errorf("reading the Spec schema: the commands %q and %q give one name", earlier, command), i)
		}

		taken[pascal] = command
	}

	return nil
}

func checkCommands(b Binary) error {
	mistakes := []error{}

	for _, key := range b.Config {
		mistakes = append(mistakes, atKey(key.Name, checkCommandsOf(key, b)))
	}

	return errors.Join(mistakes...)
}

func checkCommandsOf(key Key, b Binary) error {
	if len(b.Commands) == 0 && len(key.Commands) > 0 {
		return fmt.Errorf("x-commands names %q and the Spec schema names no command", key.Commands[0])
	}

	if len(b.Commands) > 0 && len(key.Commands) == 0 && !key.General {
		return fmt.Errorf("it names no command in x-commands, only a key with x-general: true belongs to every command")
	}

	for _, command := range key.ArgumentOf {
		if !slices.Contains(key.Commands, command) {
			return fmt.Errorf("x-argument-of names %q, the commands that read the key are %s", command, cmp.Or(strings.Join(key.Commands, ", "), "none"))
		}
	}

	needed := key.needs()

	if key.General && key.LocatesFile {
		for _, name := range needed {
			if other, _ := find(b.Config, name); !other.General {
				return fmt.Errorf("every command reads its default, so the key %q in the default needs x-general: true as well", name)
			}
		}
	}

	if file := slices.IndexFunc(b.Config, func(k Key) bool { return k.ConfigFile && !k.General }); file != -1 && key.InFile {
		needed = append(needed, b.Config[file].Name)
	}

	for _, command := range key.Commands {
		if !slices.Contains(b.Commands, command) {
			return fmt.Errorf("x-commands names %q, the commands are %s", command, strings.Join(b.Commands, ", "))
		}

		for _, name := range needed {
			if other, _ := find(b.Config, name); !slices.Contains(other.Commands, command) && (!other.General || !other.LocatesFile) {
				return fmt.Errorf("the command %s reads it without %q, which it depends on", command, name)
			}
		}
	}

	return nil
}
