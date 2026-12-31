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

package hexgo

import (
	"fmt"
	"path"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	formattingTypes      = "formattingtypes"
	formattingPlace      = "internal/types/" + formattingTypes
	formatterPlace       = "internal/adapter/formatteradapter"
	formattingController = "internal/controller/formattingcontroller"
)

type formatView struct {
	Name     string
	Exported string
}

func (w *writer) addFormatting() error {
	formats := []formatView{}
	for _, name := range w.tool.Formats() {
		formats = append(formats, formatView{Name: name, Exported: goname.Exported(name)})
	}

	if len(formats) == 0 {
		return nil
	}

	if w.typesPackage() == formattingTypes {
		return fmt.Errorf("the generator writes the package %s for the key formatting, and the program %s needs a package with the same name for its types, choose another name for the program", formattingTypes, w.binary)
	}

	data := map[string]any{
		"Header": header, "Formats": formats, "Types": w.packageOf(formattingPlace), "Adapter": w.packageOf(formatterPlace),
	}
	templatesOf := map[string]string{
		path.Join(formattingPlace, filePrefix+"formatting.go"):      "formatting_types.go.tmpl",
		path.Join(formatterPlace, filePrefix+"port.go"):             "formatter_port.go.tmpl",
		path.Join(formattingController, filePrefix+"controller.go"): "formatting_controller.go.tmpl",
	}

	for _, format := range formats {
		templatesOf[path.Join(formatterPlace, filePrefix+format.Name+".go")] = "formatter_" + format.Name + ".go.tmpl"

		if format.Name == cellmanifest.FormatJSON || format.Name == cellmanifest.FormatYAML {
			templatesOf[path.Join(formatterPlace, filePrefix+"numbers.go")] = "formatter_numbers.go.tmpl"
		}
	}

	for place, name := range templatesOf {
		if err := w.render(place, name, data); err != nil {
			return fmt.Errorf("writing the files for formatting in cli.yaml: %w", err)
		}
	}

	return nil
}

func (w *writer) formattersOf(formatting *cellmanifest.Formatting, imports map[string]bool) []assignment {
	if formatting == nil {
		return nil
	}

	for _, place := range []string{formattingPlace, formatterPlace, formattingController} {
		imports[w.packageOf(place)] = true
	}

	formatters := []assignment{}

	for _, name := range w.tool.Formats() {
		given := ""

		switch name {
		case cellmanifest.FormatName:
			given = quotedList(formatting.ColumnOfTheName().Place())
		case cellmanifest.FormatTable:
			columns := []string{}
			for _, column := range formatting.Columns {
				hidden := ""
				if column.ShownWith != "" {
					hidden = ", IsHidden: !config." + goname.Exported(column.ShownWith)
				}

				columns = append(columns, "formatteradapter.Column{Title: "+configgen.Quote(column.Name)+", Place: []string{"+quotedList(column.Place())+"}"+hidden+"}")
			}

			given = strings.Join(columns, ", ")
		}

		exported := goname.Exported(name)
		formatters = append(formatters, assignment{Name: exported, Value: "formatteradapter.New" + exported + "(" + given + ")"})
	}

	return formatters
}

func quotedList(texts []string) string {
	quoted := make([]string, 0, len(texts))
	for _, text := range texts {
		quoted = append(quoted, configgen.Quote(text))
	}

	return strings.Join(quoted, ", ")
}
