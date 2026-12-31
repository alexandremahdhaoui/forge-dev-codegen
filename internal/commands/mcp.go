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

package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	mcpKey      = "mcp"
	enabledKey  = "enabled"
	readOnlyKey = "readOnly"
)

type MCP struct {
	Enabled  bool
	ReadOnly bool

	IsDestructive bool
	IsIdempotent  bool
	IsOpenWorld   bool
}

func readMCP(raw json.RawMessage) (*MCP, error) {
	var held map[string]json.RawMessage
	if err := json.Unmarshal(raw, &held); err != nil {
		return nil, fmt.Errorf("mcp is %s, and mcp takes the keys %s and %s", raw, enabledKey, readOnlyKey)
	}

	mcp, mistakes := &MCP{}, []error{}

	for _, key := range []struct {
		name    string
		into    *bool
		meaning string
	}{
		{enabledKey, &mcp.Enabled, "an agent may call the command"},
		{readOnlyKey, &mcp.ReadOnly, "the command changes nothing"},
	} {
		value, given := held[key.name]
		delete(held, key.name)

		switch {
		case !given:
			mistakes = append(mistakes, fmt.Errorf("mcp has no %s, write true when %s and false otherwise", key.name, key.meaning))
		case string(value) != "true" && string(value) != "false":
			mistakes = append(mistakes, refusal.At(fmt.Errorf("%s is %s, and only true or false is right", key.name, value), key.name))
		default:
			*key.into = string(value) == "true"
		}
	}

	for _, name := range slices.Sorted(maps.Keys(held)) {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("unknown key %q, the keys are %s, %s", name, enabledKey, readOnlyKey), name))
	}

	return mcp, errors.Join(mistakes...)
}

func (c Command) IsTool() bool { return c.MCP != nil && c.MCP.Enabled }

func (c Command) InputOfTheTool(declared []Command, tool cellmanifest.Tool) (string, error) {
	called := c

	for _, other := range declared {
		if other.Name == c.Preview {
			called = other
		}
	}

	properties, required := map[string]any{}, []string{}

	for _, name := range called.Listed {
		parameter := tool.Parameters[name]
		if parameter["x-secret"] == true {
			continue
		}

		property := map[string]any{"x-flag": program.FlagName(name)}

		for _, key := range []string{"additionalProperties", "default", "description", "enum", "items", "minLength", "type"} {
			if value, given := parameter[key]; given {
				property[key] = value
			}
		}

		if text, isText := property["default"].(string); isText && strings.Contains(text, "{") {
			delete(property, "default")
		}

		if parameter["default"] == nil {
			required = append(required, name)
		}

		properties[name] = property
	}

	if called.Force != "" {
		properties[force] = map[string]any{"type": "boolean", "default": false, "description": called.Force, "x-flag": force}
	}

	slices.Sort(required)

	schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}

	text, err := json.Marshal(schema)
	if err != nil {
		return "", fmt.Errorf("writing the input of the tool %q: %w", c.Name, err)
	}

	return string(text), nil
}

func refuseTheNameOfTheTools(d document, program controllers.Spec) error {
	mistakes := []error{}

	if _, taken := d.Parameters[mcpKey]; taken {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("parameter %q: the name is reserved, the generator adds the flag --%s to every program with a tool for agents", mcpKey, mcpKey), "parameters", mcpKey))
	}

	if _, taken := program.Settings.Properties[mcpKey]; taken {
		err := fmt.Errorf("the setting %s of %s has the name of the flag --%s, which the generator adds to every program with a tool for agents, rename the setting", mcpKey, controllers.File, mcpKey)
		mistakes = append(mistakes, refusal.In(refusal.Controllers, err, "settings", mcpKey))
	}

	return errors.Join(mistakes...)
}

func (c Command) refuseAWrongPromise() error {
	if c.MCP == nil || !c.MCP.ReadOnly || !c.Method.Changes {
		return nil
	}

	does := "starts a program"
	if slices.ContainsFunc(c.Controller.Functions, func(port portkinds.CommandPort) bool {
		facts := factsOf(port.Kind)

		return facts.needsChanges && !facts.isOutside
	}) {
		does = "changes files"
	}

	return refusal.At(fmt.Errorf("readOnly is true, but %s %s. Write readOnly: false", c.Calls, does), mcpKey, readOnlyKey)
}

func (m *MCP) refuseAnEditor(called Command) error {
	opensAnEditor := func(port portkinds.CommandPort) bool { return port.Kind == "editFile" }
	if m == nil || !m.Enabled || !slices.ContainsFunc(called.Controller.Functions, opensAnEditor) {
		return nil
	}

	return fmt.Errorf("enabled is true, but the controller of %s uses editFile, and an agent has no editor and no terminal. Write enabled: false, or move the method to a controller without editFile", called.Calls)
}

type factsOfAPort struct {
	needsChanges bool
	replaces     bool
	isRepeatable bool
	isOutside    bool
}

var unknownPort = factsOfAPort{replaces: true, isOutside: true}

var factsOfKinds = map[string]factsOfAPort{
	"callEngineTool":          unknownPort,
	"countUp":                 {},
	"createUuid":              {},
	"editFile":                unknownPort,
	"gitBuildCommit":          {},
	"gitBuildMerge":           {},
	"gitClone":                {needsChanges: true, isOutside: true},
	"gitFetch":                {replaces: true, isOutside: true},
	"gitMoveBranch":           {needsChanges: true, replaces: true},
	"gitPush":                 {needsChanges: true, replaces: true, isOutside: true},
	"gitReadBranch":           {},
	"gitReadSkippedFiles":     {},
	"gitVerifyCommit":         {},
	"readClock":               {},
	"readConfig":              {isRepeatable: true},
	"readCronTable":           {},
	"readDirectoryNames":      {},
	"readFile":                {},
	"readFiles":               {},
	"readReadableFiles":       {},
	"readProgramOutput":       unknownPort,
	"readTypedDocuments":      {},
	"removeFile":              {needsChanges: true, replaces: true, isRepeatable: true},
	"removeManagedFile":       {needsChanges: true, replaces: true, isRepeatable: true},
	"removeOtherManagedFiles": {needsChanges: true, replaces: true, isRepeatable: true},
	"runProgram":              {needsChanges: true, replaces: true, isOutside: true},
	"verifyToken":             {isOutside: true},
	"writeCronTable":          {needsChanges: true, replaces: true, isRepeatable: true},
	"writeFile":               {needsChanges: true, replaces: true, isRepeatable: true},
	"writeManagedFile":        {needsChanges: true, replaces: true, isRepeatable: true},
}

func (m *MCP) addHints(called Command, isPreview bool, program controllers.Spec) {
	if m == nil {
		return
	}

	ports := factsOfPorts(called.Controller, program)
	ports = slices.DeleteFunc(ports, func(p factsOfAPort) bool { return p.needsChanges && (isPreview || !called.Method.Changes) })

	m.IsOpenWorld = slices.ContainsFunc(ports, func(p factsOfAPort) bool { return p.isOutside })

	if m.ReadOnly {
		m.IsIdempotent = true

		return
	}

	m.IsDestructive = slices.ContainsFunc(ports, func(p factsOfAPort) bool { return p.replaces })
	m.IsIdempotent = len(ports) > 0 && !slices.ContainsFunc(ports, func(p factsOfAPort) bool { return !p.isRepeatable })
}

func factsOfPorts(controller controllers.Controller, program controllers.Spec) []factsOfAPort {
	facts := []factsOfAPort{}

	for _, port := range controller.Functions {
		facts = append(facts, factsOf(port.Kind))
	}

	for _, name := range controller.Ports {
		facts = append(facts, factsOfANamedPort(name, program))
	}

	return facts
}

func factsOf(kind string) factsOfAPort {
	if facts, known := factsOfKinds[kind]; known {
		return facts
	}

	return unknownPort
}

func OnlyReads(kind string) bool {
	facts := factsOf(kind)

	return !facts.needsChanges && !facts.replaces
}

func factsOfANamedPort(name string, program controllers.Spec) factsOfAPort {
	at := slices.IndexFunc(program.KindPorts, func(port portkinds.Port) bool { return port.Name == name })
	if at >= 0 {
		return factsOf(program.KindPorts[at].Kind)
	}

	for _, store := range program.Stores {
		if store.Name == name {
			return factsOfAPort{replaces: true}
		}

		if store.Publishes != nil && store.Publishes.Port() == name {
			return factsOfAPort{}
		}
	}

	return unknownPort
}
