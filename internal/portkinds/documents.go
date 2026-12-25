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

package portkinds

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge/pkg/documentcontroller"
	forgetypes "github.com/alexandremahdhaoui/forge/pkg/documenttypes"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/documenttypes"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	settingOfASchema = "schema"
	typedDocuments   = "typedDocuments"
	placeOfTheSchema = "{schema}"
)

var (
	runtimeFunctions = template.FuncMap{"quote": configgen.Quote}

	everyBraceWithAMeaning = regexp.MustCompile(`\\[pPx]\{[^}]*\}|\\.|\[\^?\]?(\\.|\[:\^?\w+:\]|[^\]\\])*\]|\{\d+(,\d*)?\}`)
)

func (k Kind) checkTypedDocuments() error {
	schemas := 0

	for _, setting := range k.Settings {
		if setting.Type == settingOfASchema {
			schemas++
		}
	}

	if k.Answers == typedDocuments && schemas != 1 || k.Answers != typedDocuments && schemas > 0 {
		return fmt.Errorf("the answer %s and one setting of the type %s belong together", typedDocuments, settingOfASchema)
	}

	return nil
}

func checkSchemaName(port CommandPort, setting string) error {
	named, given := port.Settings[setting]
	if !given {
		return fmt.Errorf("%s names no %s in its spec, %s is the name of a schema of the OpenAPI document", port.Kind, setting, setting)
	}

	if !rustname.IsPascalIdent(named) {
		return fmt.Errorf("%s names %q as its %s, the name of a schema starts with an upper case letter and holds letters and digits", port.Kind, named, setting)
	}

	return nil
}

func (f portFunction) schema() string {
	for setting, value := range f.parameters {
		if f.kind.Settings[setting].Type == settingOfASchema {
			return value
		}
	}

	return ""
}

func (f portFunction) answers(cratePath string) string {
	schema := f.schema()

	return strings.ReplaceAll(rustTypes[f.kind.Answers].Spelled, placeOfTheSchema, cratePath+"types::"+rustname.Snake(schema)+"::"+schema)
}

func (c CommandPorts) schemas() []string {
	names := map[string]bool{}

	for _, command := range c.commands {
		for _, function := range command.functions {
			if schema := function.schema(); schema != "" {
				names[schema] = true
			}
		}
	}

	return sortedKeys(names)
}

func (c CommandPorts) Described(openAPI []byte) (CommandPorts, error) {
	names := c.schemas()
	if len(names) == 0 {
		return c, nil
	}

	if len(openAPI) == 0 {
		return CommandPorts{}, fmt.Errorf("a port names the schema %s, and forge-dev.yaml names no OpenAPI document, add openapi.specPath", names[0])
	}

	if err := refuseWhatTheProgramRefuses(string(openAPI)); err != nil {
		return CommandPorts{}, err
	}

	c.openAPI, c.types = string(openAPI), nil
	mistakes := []error{}

	for _, name := range names {
		types, err := documenttypes.Read(openAPI, name)
		if err != nil {
			mistakes = append(mistakes, fmt.Errorf("the schema %s of a port: %w", name, err))
		}

		for _, t := range types {
			if !slices.ContainsFunc(c.types, func(other documenttypes.Type) bool { return other.Name == t.Name }) {
				c.types = append(c.types, t)
			}
		}
	}

	if err := errors.Join(mistakes...); err != nil {
		return CommandPorts{}, err
	}

	return c, nil
}

func refuseWhatTheProgramRefuses(openAPI string) error {
	mistakes := []error{}
	document := documentcontroller.ReadDocument(refusal.OpenAPI, openAPI)

	for _, finding := range document.Findings {
		wrong := fmt.Errorf("the document that openapi.specPath names: line %d, column %d: %s", finding.Line, finding.Column, finding.Message)
		mistakes = append(mistakes, refusal.In(refusal.OpenAPI, wrong, placeOf(finding.Field, document.Schemas)...))
	}

	for _, name := range sortedKeys(document.Schemas) {
		if refused := refusedOnlyByRust(document.Schemas[name], map[*forgetypes.Schema]bool{}); refused != nil {
			wrong := fmt.Errorf("the document that openapi.specPath names: schema %q: %w", name, refused)
			mistakes = append(mistakes, refusal.In(refusal.OpenAPI, wrong, "components", "schemas", name))
		}
	}

	return errors.Join(mistakes...)
}

func refusedOnlyByRust(schema *forgetypes.Schema, seen map[*forgetypes.Schema]bool) error {
	if schema == nil || seen[schema] {
		return nil
	}

	seen[schema] = true

	lengths := map[string]*int{
		"maxItems": schema.MaxItems, "maxLength": schema.MaxLength, "minItems": schema.MinItems, "minLength": schema.MinLength,
	}

	for _, word := range sortedKeys(lengths) {
		if length := lengths[word]; length != nil && *length < 0 {
			return fmt.Errorf("%s is %d, write a number from 0", word, *length)
		}
	}

	if strings.Contains(everyBraceWithAMeaning.ReplaceAllString(schema.Pattern, ""), "{") {
		return fmt.Errorf("the pattern %q holds a plain brace that Rust cannot read, write \\{ for this brace", schema.Pattern)
	}

	parts := slices.Concat(schema.AllOf, schema.OneOf, []*forgetypes.Schema{schema.Items, schema.AdditionalProperties})
	for _, property := range schema.Properties {
		parts = append(parts, property.Schema)
	}

	for _, part := range parts {
		if err := refusedOnlyByRust(part, seen); err != nil {
			return err
		}
	}

	return nil
}

func placeOf[S any](field string, schemas map[string]S) []any {
	below, isSchema := strings.CutPrefix(field, "components.schemas.")
	name, _, _ := strings.Cut(below, ".")

	if _, declared := schemas[name]; !isSchema || !declared {
		return nil
	}

	return []any{"components", "schemas", name}
}

func (c CommandPorts) DocumentTypes() []documenttypes.Type { return c.types }

func (c CommandPorts) documentFiles(data runtimeData) ([]File, error) {
	if names := c.schemas(); len(names) > 0 && c.types == nil {
		return nil, fmt.Errorf("the schema %s of a port is not read yet", names[0])
	}

	files := []File{}

	for _, t := range c.types {
		data.Schema = t
		file := File{Layer: "types", Alias: t.Snake}

		if err := c.render(rustRuntime, "types_document.rs", data, &file); err != nil {
			return nil, err
		}

		files = append(files, file)
	}

	return files, nil
}
