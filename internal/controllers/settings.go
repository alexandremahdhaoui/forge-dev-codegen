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

package controllers

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	StateDir = "stateDir"
	Force    = "force"
)

var (
	formats           = []string{cellmanifest.FormatDirectory, cellmanifest.FormatDuration, cellmanifest.FormatProgram}
	formatsOfCommands = []string{cellmanifest.FormatDirectory, cellmanifest.FormatDuration, cellmanifest.FormatFile, cellmanifest.FormatProgram}

	reservedParameters = map[string]string{
		StateDir: "the generator adds it to every tool that changes something",
		Force:    "the generator adds the flag --force to every command that changes something",
		"help":   "every command has the flag --help",
	}

	shortFlag = regexp.MustCompile(`^[A-Za-z]$`)

	reservedShortFlags = map[string]string{"h": "--help", "o": "--output", "V": "--version"}
)

type Parameters struct {
	Properties map[string]map[string]any
	Required   []string
	OfCommands bool
}

type parameter struct {
	Type                 string          `json:"type"`
	Format               string          `json:"format"`
	Description          string          `json:"description"`
	Default              any             `json:"default"`
	Enum                 []any           `json:"enum"`
	MinLength            *int            `json:"minLength"`
	Items                json.RawMessage `json:"items"`
	AdditionalProperties json.RawMessage `json:"additionalProperties"`
	ShortFlag            *string         `json:"shortFlag"`
	XEnv                 string          `json:"x-env"`
	XSecret              bool            `json:"x-secret"`
}

func (p *Parameters) Add(name string, raw configgen.Entry) error {
	if !camelCase.MatchString(name) {
		return fmt.Errorf("the name is not camel case")
	}

	if reason, reserved := reservedParameters[name]; reserved {
		return fmt.Errorf("the name is reserved, %s", reason)
	}

	var declared parameter
	if err := raw.Decode(&declared); err != nil {
		return err
	}

	if err := configgen.CheckType(declared.Type); err != nil {
		return err
	}

	if err := declared.check(p.OfCommands); err != nil {
		return err
	}

	if name == cellmanifest.HomeDir && declared.XEnv != "HOME" {
		return fmt.Errorf("it needs x-env: HOME, the usual path of the config file starts with the home directory")
	}

	property := map[string]any{}
	if err := json.Unmarshal(raw, &property); err != nil {
		return err
	}

	key, err := json.Marshal(cellmanifest.ConfigProperty(property))
	if err != nil {
		return fmt.Errorf("writing the config key: %w", err)
	}

	if err := configgen.CheckKey(name, key, declared.Default == nil); err != nil {
		return err
	}

	if declared.Default == nil {
		p.Required = append(p.Required, name)
	}

	if p.Properties == nil {
		p.Properties = map[string]map[string]any{}
	}

	p.Properties[name] = property

	return nil
}

func (p parameter) check(isOfCommands bool) error {
	formats := formats
	if isOfCommands {
		formats = formatsOfCommands
	}

	if p.Description == "" {
		return fmt.Errorf("it has no description, --help prints the description")
	}

	if p.MinLength != nil && !p.XSecret {
		return refusal.At(fmt.Errorf("minLength needs x-secret: true, the key demands a longer secret"), "minLength")
	}

	if p.XSecret {
		if err := configgen.CheckSecret(p.Type, p.Format, p.Enum); err != nil {
			return err
		}

		if p.Default != nil {
			return refusal.At(fmt.Errorf("it carries x-secret and a default, git holds no secret"), "default")
		}
	}

	if p.Format != "" && !slices.Contains(formats, p.Format) {
		return refusal.At(fmt.Errorf("format %q generates nothing, the formats are %s", p.Format, strings.Join(formats, ", ")), "format")
	}

	if slices.Contains(append(cellmanifest.PathFormats(), cellmanifest.FormatFile), p.Format) && (p.Type != "string" || p.Enum != nil) {
		return refusal.At(fmt.Errorf("format %s needs type: string and no enum", p.Format), "format")
	}

	return refusal.At(p.checkShortFlag(isOfCommands), cellmanifest.ShortFlag)
}

func (p parameter) checkShortFlag(isOfCommands bool) error {
	if p.ShortFlag == nil {
		return nil
	}

	if !isOfCommands {
		return fmt.Errorf("it carries shortFlag, and only a parameter in the file of the commands has a short flag")
	}

	if !shortFlag.MatchString(*p.ShortFlag) {
		return fmt.Errorf("shortFlag is %q, a short flag is one letter, such as shortFlag: f", *p.ShortFlag)
	}

	if long, reserved := reservedShortFlags[*p.ShortFlag]; reserved {
		return fmt.Errorf("shortFlag is %q, and the generator uses -%s for %s, choose another letter", *p.ShortFlag, *p.ShortFlag, long)
	}

	return nil
}

func (p *Parameters) Names() string {
	return strings.Join(slices.Sorted(maps.Keys(p.Properties)), ", ")
}

func (s *Spec) SettingsOf(program string, parameters map[string]map[string]any) Parameters {
	all := Parameters{Properties: map[string]map[string]any{}, Required: slices.Clone(s.Settings.Required)}
	maps.Copy(all.Properties, parameters)
	maps.Copy(all.Properties, s.Settings.Properties)

	cellmanifest.AddConfigFile(all.Properties, program, s.ConfigFile)

	if s.Changes() {
		all.Properties[StateDir] = map[string]any{
			"type":        "string",
			"format":      cellmanifest.FormatDirectory,
			"default":     cellmanifest.BelowHome(all.Properties, ".local/state/"+program),
			"description": "Directory that holds the lock, the log and the list of written files",
		}
	}

	if cellmanifest.AddHomeDir(all.Properties) {
		all.Required = append(all.Required, cellmanifest.HomeDir)
	}

	maps.DeleteFunc(all.Properties, func(name string, _ map[string]any) bool {
		_, isParameter := parameters[name]

		return isParameter
	})

	return all
}

func (p *Parameters) Keys(tool, block string) ([]configgen.Key, error) {
	properties := map[string]any{}
	for name, property := range p.Properties {
		properties[name] = cellmanifest.ConfigProperty(property)
	}

	schema := map[string]any{"type": "object", "properties": properties}
	if len(p.Required) > 0 {
		schema["required"] = p.Required
	}

	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("writing the config spec: %w", err)
	}

	binary, err := configgen.FromSchema(raw, tool, block)
	if err != nil {
		return nil, fmt.Errorf("checking the parameters: %w", err)
	}

	if err := binary.CheckRustNames(); err != nil {
		return nil, refusal.At(fmt.Errorf("checking the parameters: %w", err), block)
	}

	return binary.Config, nil
}

func (s *Spec) settingsForPorts() []portkinds.Parameter {
	offered := s.SettingsOf("program", nil)
	delete(offered.Properties, cellmanifest.ConfigFile)
	delete(offered.Properties, StateDir)

	return offered.ofPorts()
}

func (p *Parameters) ofPorts() []portkinds.Parameter {
	parameters := []portkinds.Parameter{}

	for _, name := range slices.Sorted(maps.Keys(p.Properties)) {
		property := p.Properties[name]
		kind, _ := property["type"].(string)
		format, _ := property["format"].(string)

		parameters = append(parameters, portkinds.Parameter{Name: name, Type: kind, Format: format, Enum: property["enum"] != nil})
	}

	return parameters
}

func (s *Spec) SettingsReadBy(controller Controller, functions portkinds.CommandPorts, keys []configgen.Key) []string {
	names := NamesOf(functions.Command(controller.Name).Settings, keys)

	for _, port := range s.KindPorts {
		if slices.Contains(controller.Ports, port.Name) {
			names = append(names, port.SettingNames()...)
		}
	}

	for _, port := range s.ConcretePorts {
		if slices.Contains(controller.Ports, port.Name) {
			names = append(names, slices.Collect(maps.Values(port.Directories()))...)
		}
	}

	for _, called := range s.calledBy(controller) {
		names = append(names, s.SettingsReadBy(called, functions, keys)...)
	}

	return names
}

func NamesOf(fields []string, keys []configgen.Key) []string {
	names := []string{}

	for _, key := range keys {
		if slices.Contains(fields, rustname.Snake(key.Name)) {
			names = append(names, key.Name)
		}
	}

	return names
}

func (s *Spec) readSettings(d document) error {
	for _, name := range slices.Sorted(maps.Keys(d.Settings)) {
		var err error

		if name == cellmanifest.ConfigFile {
			s.ConfigFile, err = configFilePath(d.Settings[name])
		} else {
			err = s.Settings.Add(name, configgen.Entry(d.Settings[name]))
		}

		if err != nil {
			return refusal.At(fmt.Errorf("setting %q: %w", name, err), "settings", name)
		}
	}

	all := s.SettingsOf("program", nil)
	if _, err := all.Keys("program", "settings"); err != nil {
		return fmt.Errorf("settings: %w", err)
	}

	home, declared := all.Properties[cellmanifest.HomeDir]
	delete(all.Properties, cellmanifest.HomeDir)

	if declared && s.Settings.Properties[cellmanifest.HomeDir] != nil && cellmanifest.AddHomeDir(all.Properties) && reflect.DeepEqual(home, all.Properties[cellmanifest.HomeDir]) {
		return refusal.At(fmt.Errorf("setting %q: the generator adds the same setting itself, so remove it", cellmanifest.HomeDir), "settings", cellmanifest.HomeDir)
	}

	return nil
}

func configFilePath(raw json.RawMessage) (string, error) {
	var line struct {
		Default string `json:"default"`
	}

	if err := configgen.Decode(raw, &line); err != nil {
		return "", err
	}

	if line.Default == "" {
		return "", fmt.Errorf("it names no default, remove the line to keep the usual path")
	}

	return line.Default, nil
}
