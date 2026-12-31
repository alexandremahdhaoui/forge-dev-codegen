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

package cellmanifest

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

type Tool struct {
	Name        string                    `json:"name" yaml:"name"`
	Description string                    `json:"description" yaml:"description"`
	Parameters  map[string]map[string]any `json:"parameters,omitempty" yaml:"parameters,omitempty"`
	General     []string                  `json:"general,omitempty" yaml:"general,omitempty"`
	Commands    []Command                 `json:"commands" yaml:"commands"`
}

type Command struct {
	Name        string   `json:"name" yaml:"name"`
	Description string   `json:"description" yaml:"description"`
	Parameters  []string `json:"parameters,omitempty" yaml:"parameters,omitempty"`
	Arguments   []string `json:"arguments,omitempty" yaml:"arguments,omitempty"`
	Input       []string `json:"input,omitempty" yaml:"input,omitempty"`
	Force       string   `json:"force,omitempty" yaml:"force,omitempty"`
	Calls       string   `json:"calls,omitempty" yaml:"calls,omitempty"`
	Changes     bool     `json:"changes,omitempty" yaml:"changes,omitempty"`
	Preview     string   `json:"preview,omitempty" yaml:"preview,omitempty"`
	MCP         bool     `json:"mcp,omitempty" yaml:"mcp,omitempty"`
	ReadOnly    bool     `json:"readOnly,omitempty" yaml:"readOnly,omitempty"`

	Formatting *Formatting `json:"formatting,omitempty" yaml:"formatting,omitempty"`

	DisableFlagParsing bool `json:"disableFlagParsing,omitempty" yaml:"disableFlagParsing,omitempty"`
}

type Formatting struct {
	Default    string   `json:"default" yaml:"default"`
	Formats    []string `json:"formats" yaml:"formats"`
	Columns    []Column `json:"columns,omitempty" yaml:"columns,omitempty"`
	SelectedBy string   `json:"selectedBy,omitempty" yaml:"selectedBy,omitempty"`
}

func (f Formatting) ColumnOfTheName() Column {
	if at := slices.IndexFunc(f.Columns, func(c Column) bool { return c.Name == titleOfTheName }); at != -1 {
		return f.Columns[at]
	}

	return Column{Name: titleOfTheName, Value: FormatName}
}

type Column struct {
	Name  string `json:"name" yaml:"name"`
	Value string `json:"value" yaml:"value"`

	ShownWith string `json:"shownWith,omitempty" yaml:"shownWith,omitempty"`
}

func (c Column) Place() []string { return strings.Split(c.Value, ".") }

const (
	OutputFlag = "output"
	ShortFlag  = "shortFlag"

	FormatJSON  = "json"
	FormatName  = "name"
	FormatTable = "table"
	FormatYAML  = "yaml"

	titleOfTheName = "NAME"
)

func Formats() []string { return []string{FormatJSON, FormatName, FormatTable, FormatYAML} }

var (
	commandNamePattern   = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*( [a-z][a-z0-9]*(-[a-z0-9]+)*)?$`)
	parameterNamePattern = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
)

const FormOfACommandName = "one or two words in kebab case"

func IsCommandName(name string) bool { return commandNamePattern.MatchString(name) }

func ToolNameOf(command string) string { return strings.ReplaceAll(command, " ", "-") }

const (
	FormatConfigFile = "config-file"
	FormatDirectory  = "directory"
	FormatDuration   = "duration"
	FormatFile       = "file"
	FormatProgram    = "program"
)

func PathFormats() []string { return []string{FormatDirectory, FormatProgram} }

func IsPath(property map[string]any) bool {
	format, _ := property["format"].(string)

	return slices.Contains(PathFormats(), format)
}

func IsListOfObjects(property map[string]any) bool {
	items, _ := property["items"].(map[string]any)

	return property["type"] == "array" && items["type"] == "object"
}

func ConfigProperty(property map[string]any) map[string]any {
	out := maps.Clone(property)
	delete(out, ShortFlag)

	isAPath := IsPath(property) || property["format"] == FormatFile
	if isAPath {
		delete(out, "format")
	}

	if isAPath || property["format"] == FormatConfigFile {
		out["minLength"] = 1
	}

	return out
}

func (t Tool) CommandOf(words []string) (command Command, others []string, isDeclared bool) {
	for count := min(2, len(words)); count > 0; count-- {
		if command, isDeclared = t.Command(strings.Join(words[:count], " ")); isDeclared {
			return command, words[count:], true
		}
	}

	return Command{}, words, false
}

func (t Tool) Command(name string) (Command, bool) {
	at := slices.IndexFunc(t.Commands, func(c Command) bool { return c.Name == name })
	if at == -1 {
		return Command{}, false
	}

	return t.Commands[at], true
}

func (t Tool) ReadsAFile() bool {
	for _, property := range t.Parameters {
		if property["format"] == FormatFile {
			return true
		}
	}

	return false
}

func (t Tool) AnAgentForces() bool {
	return slices.ContainsFunc(t.Commands, func(c Command) bool { return c.MCP && c.Force != "" })
}

func (t Tool) Formats() []string {
	return slices.DeleteFunc(Formats(), func(name string) bool {
		return !slices.ContainsFunc(t.Commands, func(c Command) bool {
			return c.Formatting != nil && slices.Contains(c.Formatting.Formats, name)
		})
	})
}

func (t Tool) Changes() bool {
	return slices.ContainsFunc(t.Commands, func(c Command) bool { return c.Changes })
}

func (t Tool) validate(cell string) error {
	if t.Name == "" {
		return fmt.Errorf("cell %q provides a tool with no name", cell)
	}

	for _, name := range sortedKeys(t.Parameters) {
		if !parameterNamePattern.MatchString(name) {
			return fmt.Errorf("parameter %q of tool %q is not camel case", name, t.Name)
		}
	}

	for _, name := range t.General {
		if _, declared := t.Parameters[name]; !declared {
			return fmt.Errorf("general names parameter %q, which tool %q does not declare", name, t.Name)
		}
	}

	seen := map[string]bool{}

	for _, command := range t.Commands {
		if seen[command.Name] {
			return fmt.Errorf("tool %q has command %q twice", t.Name, command.Name)
		}

		seen[command.Name] = true

		if !IsCommandName(command.Name) {
			return fmt.Errorf("command name %q of tool %q is not %s", command.Name, t.Name, FormOfACommandName)
		}
	}

	for _, command := range t.Commands {
		if err := command.validate(t); err != nil {
			return err
		}
	}

	return nil
}

func (c Command) validate(t Tool) error {
	for _, name := range c.Parameters {
		if _, declared := t.Parameters[name]; !declared {
			return fmt.Errorf("command %q names parameter %q, which tool %q does not declare", c.Name, name, t.Name)
		}
	}

	for _, name := range slices.Concat(c.Arguments, c.Input) {
		if !slices.Contains(c.Parameters, name) {
			return fmt.Errorf("command %q uses parameter %q and does not list it under parameters", c.Name, name)
		}
	}

	if c.Preview == "" {
		if !callPattern.MatchString(c.Calls) {
			return fmt.Errorf("command %q calls %q, a call is written Controller.method", c.Name, c.Calls)
		}

		return nil
	}

	if shown, _ := t.Command(c.Preview); !shown.Changes {
		return fmt.Errorf("command %q previews %q, which is no command that changes something", c.Name, c.Preview)
	}

	return nil
}
