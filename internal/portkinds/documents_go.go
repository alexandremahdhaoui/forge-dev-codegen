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
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/documenttypes"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
)

type goDocument struct {
	Name          string
	Reader        string
	Discriminator string
	Choices       []goDocumentChoice
	Fields        []goDocumentField
}

type goDocumentChoice struct {
	Word   string
	Name   string
	Type   string
	Reader string
}

type goDocumentField struct {
	Key    string
	Name   string
	Type   string
	Reader string
}

func (c CommandPorts) goDocuments() ([]goDocument, error) {
	if names := c.schemas(); len(names) > 0 && c.types == nil {
		return nil, fmt.Errorf("the schema %s of a port is not read yet", names[0])
	}

	documents := []goDocument{}

	for _, t := range c.types {
		document := goDocument{Name: t.Name, Reader: readerOf(t.Name), Discriminator: t.Discriminator}

		for _, choice := range t.Choices {
			document.Choices = append(document.Choices, goDocumentChoice{Word: choice.Word, Name: choice.Variant, Type: choice.Type, Reader: readerOf(choice.Type)})
		}

		owners := map[string]string{}

		for _, field := range t.Fields {
			name := goname.Exported(field.Name)
			if other, taken := owners[name]; taken {
				return nil, fmt.Errorf("the schema %s of a port: the properties %q and %q both have the name %s in Go", t.Name, other, field.Name, name)
			}

			owners[name] = field.Name
			spelled, reader := inGo(field.Shape)
			document.Fields = append(document.Fields, goDocumentField{Key: field.Name, Name: name, Type: spelled, Reader: reader})
		}

		documents = append(documents, document)
	}

	return documents, nil
}

func readerOf(schema string) string { return "valueOf" + schema }

func inGo(shape documenttypes.Shape) (spelled, reader string) {
	if shape.Item != nil {
		spelled, reader = inGo(*shape.Item)
	}

	switch shape.Kind {
	case documenttypes.List:
		return "[]" + spelled, "listOf(" + reader + ")"
	case documenttypes.Map:
		return "map[string]" + spelled, "mapOf(" + reader + ")"
	case documenttypes.Optional:
		return "*" + spelled, "optionalOf(" + reader + ")"
	case documenttypes.Named:
		return shape.Type, readerOf(shape.Type)
	case "boolean":
		return "bool", "truthIn"
	case "integer":
		return "int64", "wholeNumberIn"
	case "number":
		return "float64", "numberIn"
	default:
		return "string", "textIn"
	}
}
