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

package hexrust

import (
	"fmt"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type specProperty struct {
	Type         string        `json:"type"`
	Format       string        `json:"format,omitempty"`
	Default      *any          `json:"default,omitempty"`
	Description  string        `json:"description,omitempty"`
	Env          string        `json:"x-env,omitempty"`
	Flag         string        `json:"x-flag,omitempty"`
	MinLength    int           `json:"minLength,omitempty"`
	Secret       bool          `json:"x-secret,omitempty"`
	RequiredWhen *requiredWhen `json:"x-required-when,omitempty"`
	Commands     []string      `json:"x-commands,omitempty"`

	ListenProtocol string `json:"x-listen-protocol,omitempty"`
}

type specSchema struct {
	Type       string         `json:"type"`
	Required   []string       `json:"required,omitempty"`
	Properties map[string]any `json:"properties"`
	Commands   []string       `json:"x-commands,omitempty"`
}

type specComponents struct {
	Schemas map[string]specSchema `json:"schemas"`
}

type specInfo struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version"`
}

type specDocument struct {
	OpenAPI    string         `json:"openapi"`
	Info       specInfo       `json:"info"`
	Components specComponents `json:"components"`
}

func describe(key specKey, binary string) string {
	if key.Description != "" {
		return key.Description
	}

	return "The " + strings.ReplaceAll(key.Key, "_", " ") + " of " + binary
}

func (p plan) envName(key string) string {
	return p.EnvPrefix + "_" + rustname.Upper(key)
}

func (p plan) withItsVariable(name string, property map[string]any) map[string]any {
	named := cellmanifest.ConfigProperty(property)
	if _, isNamed := named["x-env"]; !isNamed && !cellmanifest.IsListOfObjects(property) {
		named["x-env"] = p.envName(name)
	}

	return named
}

func FlagName(key string) string {
	return strings.ReplaceAll(rustname.Snake(key), "_", "-")
}

func ConfigSpec(p plan) (string, error) {
	properties := map[string]any{}
	required := []string{}

	for _, key := range p.Keys {
		if key.Required {
			required = append(required, key.Key)
		}

		if key.Property != nil {
			properties[key.Key] = p.parameterProperty(key)

			continue
		}

		property := specProperty{
			Type:         key.Type,
			Description:  describe(key, p.Binary),
			Env:          p.envName(key.Key),
			Flag:         FlagName(key.Key),
			Secret:       key.Secret,
			RequiredWhen: key.RequiredWhen,
			Commands:     key.Commands,

			ListenProtocol: key.ListenProtocol,
		}

		switch key.Format {
		case "":
		case cellmanifest.FormatDuration:
			property.Format = key.Format
		default:
			property.MinLength = 1
		}

		if key.Default != nil {
			value := key.Default
			property.Default = &value
		}

		properties[key.Key] = property
	}

	doc := specDocument{
		OpenAPI: "3.0.3",
		Info:    specInfo{Title: p.Binary, Description: p.Description, Version: p.Version},
		Components: specComponents{
			Schemas: map[string]specSchema{
				"Spec": {Type: "object", Required: required, Properties: properties, Commands: p.commandNames()},
			},
		},
	}

	body, err := yaml.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("emitting the config spec: %w", err)
	}

	return yamlHeader + "\n" + string(body), nil
}
