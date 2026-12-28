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

package program

import (
	"fmt"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type ConfigDocument struct {
	Header      string
	Binary      string
	EnvPrefix   string
	Version     string
	Description string
	Commands    []string
	Keys        []Key
}

type Key struct {
	Key          string
	Owner        string
	Type         string
	Required     bool
	RequiredWhen *RequiredWhen
	Secret       bool
	Default      any
	Description  string
	Format       string
	General      bool
	Commands     []string
	ArgumentOf   []string
	Property     map[string]any

	ListenProtocol string
}

type RequiredWhen struct {
	Key    string `json:"key"`
	Equals string `json:"equals"`
}

type specProperty struct {
	Type         string        `json:"type"`
	Format       string        `json:"format,omitempty"`
	Default      *any          `json:"default,omitempty"`
	Description  string        `json:"description,omitempty"`
	Env          string        `json:"x-env,omitempty"`
	Flag         string        `json:"x-flag,omitempty"`
	MinLength    int           `json:"minLength,omitempty"`
	Secret       bool          `json:"x-secret,omitempty"`
	RequiredWhen *RequiredWhen `json:"x-required-when,omitempty"`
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

func DeclaredKey(key, owner string, declared cellmanifest.ConfigField) Key {
	return Key{
		Key:         key,
		Owner:       owner,
		Type:        specType(declared.Type),
		Required:    declared.Required,
		Secret:      declared.Secret,
		Default:     declared.Default,
		Description: declared.Description,
		Format:      declared.Format,
	}
}

func (k Key) PickedBy(choice, adapter string) Key {
	if !k.Required {
		return k
	}

	k.Required = false
	k.RequiredWhen = &RequiredWhen{Key: choice, Equals: adapter}

	return k
}

func specType(fieldType string) string {
	switch fieldType {
	case cellmanifest.FieldTypeInteger, cellmanifest.FieldTypeDuration:
		return "integer"
	case cellmanifest.FieldTypeBoolean:
		return "boolean"
	default:
		return "string"
	}
}

func EnvName(prefix, key string) string { return prefix + "_" + rustname.Upper(key) }

func WithItsVariable(prefix, name string, property map[string]any) map[string]any {
	named := cellmanifest.ConfigProperty(property)
	if _, isNamed := named["x-env"]; !isNamed && !cellmanifest.IsListOfObjects(property) {
		named["x-env"] = EnvName(prefix, name)
	}

	return named
}

func (d ConfigDocument) Content() (string, error) {
	properties := map[string]any{}
	required := []string{}

	for _, key := range d.Keys {
		if key.Required {
			required = append(required, key.Key)
		}

		if key.Property != nil {
			properties[key.Key] = d.propertyOfAParameter(key)
		} else {
			properties[key.Key] = d.property(key)
		}
	}

	body, err := yaml.Marshal(specDocument{
		OpenAPI: "3.0.3",
		Info:    specInfo{Title: d.Binary, Description: d.Description, Version: d.Version},
		Components: specComponents{
			Schemas: map[string]specSchema{
				"Spec": {Type: "object", Required: required, Properties: properties, Commands: d.Commands},
			},
		},
	})
	if err != nil {
		return "", fmt.Errorf("emitting the config spec: %w", err)
	}

	return d.Header + "\n" + string(body), nil
}

func (d ConfigDocument) Read() (configgen.Binary, error) {
	content, err := d.Content()
	if err != nil {
		return configgen.Binary{}, err
	}

	binary, err := configgen.FromOpenAPI([]byte(content), d.Binary)
	if err != nil {
		return configgen.Binary{}, refusal.InAnotherFile(fmt.Errorf("wiring the config: %w", err))
	}

	return binary, nil
}

func (d ConfigDocument) property(key Key) specProperty {
	property := specProperty{
		Type:         key.Type,
		Description:  key.Description,
		Env:          EnvName(d.EnvPrefix, key.Key),
		Flag:         FlagName(key.Key),
		Secret:       key.Secret,
		RequiredWhen: key.RequiredWhen,
		Commands:     key.Commands,

		ListenProtocol: key.ListenProtocol,
	}

	if property.Description == "" {
		property.Description = "The " + strings.ReplaceAll(key.Key, "_", " ") + " of " + d.Binary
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

	return property
}

func (d ConfigDocument) propertyOfAParameter(key Key) map[string]any {
	property := WithItsVariable(d.EnvPrefix, key.Key, key.Property)

	if len(key.Commands) > 0 {
		property["x-commands"] = key.Commands
	}

	if key.General {
		property["x-general"] = true
	}

	if len(key.ArgumentOf) > 0 {
		property["x-argument-of"] = key.ArgumentOf
	}

	return property
}

func SortKeys(keys []Key) error {
	slices.SortStableFunc(keys, func(a, b Key) int { return strings.Compare(a.Key, b.Key) })

	for i := 1; i < len(keys); i++ {
		if keys[i].Key == keys[i-1].Key {
			return fmt.Errorf(
				"wiring the config: %s and %s both spell the config key %q, rename one so each key has one owner",
				keys[i-1].Owner, keys[i].Owner, keys[i].Key,
			)
		}
	}

	return nil
}
