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
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	stateDir = "stateDir"
	force    = "force"
)

var (
	parameterName = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
	commandName   = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

	formats = []string{cellmanifest.FormatDirectory, cellmanifest.FormatDuration, cellmanifest.FormatProgram}

	reservedParameters = map[string]string{
		stateDir: "the generator adds it to every tool that changes something",
		force:    "the generator adds the flag --force to every command that changes something",
		"help":   "every command has the flag --help",
	}

	reservedCommands = map[string]string{
		"serve": "hexagonal-rust adds it to every tool with a server",
		"help":  "every tool has the flag --help",
	}
)

type document struct {
	Parameters map[string]json.RawMessage `json:"parameters"`
	Commands   map[string]json.RawMessage `json:"commands"`
	Errors     map[string]json.RawMessage `json:"errors"`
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
	XEnv                 string          `json:"x-env"`
	XSecret              bool            `json:"x-secret"`
}

type declaredCommand struct {
	Description string            `json:"description"`
	Parameters  []string          `json:"parameters"`
	Arguments   []string          `json:"arguments"`
	Ports       []json.RawMessage `json:"ports"`
	Preview     string            `json:"preview"`
}

type command struct {
	Name        string
	Description string
	Listed      []string
	Arguments   []string
	Kinds       []portkinds.CommandPort
	Foreign     []string
	Preview     string
}

type spec struct {
	Tool       string
	Properties map[string]map[string]any
	Required   []string
	Commands   []command
	Errors     []DeclaredError
}

func parse(doc []byte, tool string) (spec, error) {
	raw, err := yaml.YAMLToJSONStrict(doc)
	if err != nil {
		return spec{}, fmt.Errorf("parsing the document: %w", err)
	}

	if err := configgen.RefuseASecondDocument(doc); err != nil {
		return spec{}, err
	}

	var d document
	if err := configgen.Decode(raw, &d); err != nil {
		return spec{}, err
	}

	if len(d.Commands) == 0 {
		return spec{}, fmt.Errorf("commands is empty, a tool has at least one command")
	}

	if d.Errors != nil && len(d.Errors) == 0 {
		return spec{}, fmt.Errorf("errors is empty, leave the key out when no command refuses anything")
	}

	s := spec{Tool: tool, Properties: map[string]map[string]any{}}

	for _, name := range slices.Sorted(maps.Keys(d.Errors)) {
		declared, err := errorOf(name, d.Errors[name], s.Errors)
		if err != nil {
			return spec{}, fmt.Errorf("error %q: %w", name, err)
		}

		s.Errors = append(s.Errors, declared)
	}

	path := ""

	for _, name := range slices.Sorted(maps.Keys(d.Parameters)) {
		var err error

		if name == cellmanifest.ConfigFile {
			path, err = configFilePath(d.Parameters[name])
		} else {
			err = s.addParameter(name, d.Parameters[name])
		}

		if err != nil {
			return spec{}, fmt.Errorf("parameter %q: %w", name, err)
		}
	}

	cellmanifest.AddConfigFile(s.Properties, tool, path)
	s.addHomeDir()

	for _, name := range slices.Sorted(maps.Keys(d.Commands)) {
		c, err := s.commandOf(name, d.Commands[name])
		if err != nil {
			return spec{}, fmt.Errorf("command %q: %w", name, err)
		}

		s.Commands = append(s.Commands, c)
	}

	return s, nil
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

func (s *spec) addHomeDir() {
	if cellmanifest.AddHomeDir(s.Properties) {
		s.Required = append(s.Required, cellmanifest.HomeDir)
	}
}

func (s *spec) addParameter(name string, raw json.RawMessage) error {
	if !parameterName.MatchString(name) {
		return fmt.Errorf("the name is not camel case")
	}

	if reason, reserved := reservedParameters[name]; reserved {
		return fmt.Errorf("the name is reserved, %s", reason)
	}

	var p parameter
	if err := configgen.Decode(raw, &p); err != nil {
		return err
	}

	if p.Description == "" {
		return fmt.Errorf("it has no description, --help prints the description")
	}

	if name == cellmanifest.HomeDir && p.XEnv != "HOME" {
		return fmt.Errorf("it needs x-env: HOME, the usual path of the config file starts with the home directory")
	}

	if p.MinLength != nil && !p.XSecret {
		return fmt.Errorf("minLength needs x-secret: true, the key demands a longer secret")
	}

	if p.XSecret {
		if err := configgen.CheckSecret(p.Type, p.Format, p.Enum); err != nil {
			return err
		}

		if p.Default != nil {
			return fmt.Errorf("it carries x-secret and a default, git holds no secret")
		}
	}

	if p.Format != "" && !slices.Contains(formats, p.Format) {
		return fmt.Errorf("format %q generates nothing, the formats are %s", p.Format, strings.Join(formats, ", "))
	}

	property := map[string]any{}
	if err := json.Unmarshal(raw, &property); err != nil {
		return err
	}

	if cellmanifest.IsPath(property) && (p.Type != "string" || p.Enum != nil) {
		return fmt.Errorf("format %s needs type: string and no enum", p.Format)
	}

	if p.Default == nil {
		s.Required = append(s.Required, name)
	}

	s.Properties[name] = property

	return nil
}

func (s *spec) commandOf(name string, raw json.RawMessage) (command, error) {
	if !commandName.MatchString(name) {
		return command{}, fmt.Errorf("the name is not kebab case")
	}

	if reason, reserved := reservedCommands[name]; reserved {
		return command{}, fmt.Errorf("the name is reserved, %s", reason)
	}

	var d declaredCommand
	if err := configgen.Decode(raw, &d); err != nil {
		return command{}, err
	}

	if d.Description == "" {
		return command{}, fmt.Errorf("it has no description, --help prints the description")
	}

	if d.Preview != "" && (d.Parameters != nil || d.Arguments != nil || d.Ports != nil) {
		return command{}, fmt.Errorf("it carries preview, so the parameters, the arguments and the ports come from the command %q", d.Preview)
	}

	c := command{
		Name:        name,
		Description: configgen.OneLine(d.Description),
		Listed:      slices.Concat(d.Parameters, d.Arguments),
		Arguments:   d.Arguments,
		Preview:     d.Preview,
	}

	for i, listed := range d.Parameters {
		if _, declared := s.Properties[listed]; !declared {
			return command{}, fmt.Errorf("it lists the parameter %q, the parameters are %s", listed, s.parameterNames())
		}

		if slices.Contains(d.Parameters[:i], listed) {
			return command{}, fmt.Errorf("it lists the parameter %q twice", listed)
		}
	}

	for i := range d.Arguments {
		if err := s.checkArgument(i, d); err != nil {
			return command{}, err
		}
	}

	for i, port := range d.Ports {
		if err := addPort(&c, port); err != nil {
			return command{}, fmt.Errorf("port %d: %w", i, err)
		}
	}

	return c, nil
}

func (s *spec) checkArgument(at int, d declaredCommand) error {
	name := d.Arguments[at]
	property, declared := s.Properties[name]
	repeats := property["type"] == "array" || property["type"] == "object"

	switch {
	case !declared:
		return fmt.Errorf("arguments lists %q, the parameters are %s", name, s.parameterNames())
	case slices.Contains(d.Arguments[:at], name):
		return fmt.Errorf("arguments lists %q twice", name)
	case slices.Contains(d.Parameters, name):
		return fmt.Errorf("parameters and arguments both list %q, one value has one spelling, so keep one of them", name)
	case property["type"] == "boolean":
		return fmt.Errorf("the argument %q is a boolean, a word without a flag does not say which value it turns on, so list it in parameters", name)
	case repeats && at < len(d.Arguments)-1:
		return fmt.Errorf("the argument %q takes every word that follows, so it stands in the last place", name)
	case at > 0 && slices.Contains(s.Required, name) && !slices.Contains(s.Required, d.Arguments[at-1]):
		return fmt.Errorf("the argument %q has a default and %q has none, so put %q first", d.Arguments[at-1], name, name)
	default:
		return nil
	}
}

func addPort(c *command, raw json.RawMessage) error {
	var trait string
	if json.Unmarshal(raw, &trait) == nil {
		if !rustname.IsPascalIdent(trait) {
			return fmt.Errorf("%q is not the name of a port of another cell, such as GreetingStore", trait)
		}

		if slices.Contains(c.Foreign, trait) {
			return fmt.Errorf("%q is listed twice", trait)
		}

		c.Foreign = append(c.Foreign, trait)

		return nil
	}

	var port portkinds.CommandPort
	if err := configgen.Decode(raw, &port); err != nil {
		return err
	}

	c.Kinds = append(c.Kinds, port)

	return nil
}

func (s *spec) parameterNames() string {
	return strings.Join(slices.Sorted(maps.Keys(s.Properties)), ", ")
}

func (s *spec) addStateDir() {
	s.Properties[stateDir] = map[string]any{
		"type":        "string",
		"format":      cellmanifest.FormatDirectory,
		"default":     cellmanifest.BelowHome(s.Properties, ".local/state/"+s.Tool),
		"description": "Directory that holds the lock, the log and the list of written files",
	}

	s.addHomeDir()
}

func (s *spec) keys() ([]configgen.Key, error) {
	properties := map[string]any{}
	for name, property := range s.Properties {
		properties[name] = cellmanifest.ConfigProperty(property)
	}

	schema := map[string]any{"type": "object", "properties": properties}
	if len(s.Required) > 0 {
		schema["required"] = s.Required
	}

	doc := map[string]any{"components": map[string]any{"schemas": map[string]any{"Spec": schema}}}

	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("writing the config spec: %w", err)
	}

	binary, err := configgen.FromOpenAPI(raw, s.Tool)
	if err != nil {
		return nil, fmt.Errorf("checking the parameters: %w", err)
	}

	if err := binary.CheckRustNames(); err != nil {
		return nil, fmt.Errorf("checking the parameters: %w", err)
	}

	taken := []string{"BTreeMap", "PathBuf", "String", "Vec"}
	for _, c := range s.Commands {
		taken = append(taken, rustname.Pascal(c.Name)+"Input")
	}

	for _, key := range binary.Config {
		if name := rustname.Pascal(key.Name); key.Type == configgen.TypeEnum && slices.Contains(taken, name) {
			return nil, fmt.Errorf("parameter %q: its enum would have the name %s, which the generated file already uses", key.Name, name)
		}
	}

	return binary.Config, nil
}
