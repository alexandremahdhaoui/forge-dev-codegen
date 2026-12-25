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
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type lineView struct {
	Format string
	Values []string
}

type commandView struct {
	Name       string
	Pascal     string
	Controller string
	Method     string
	Input      string
	Print      *lineView
	List       bool
	ExitCode   int
	Formats    bool
	SelectedBy *controllers.Field
}

type cellView struct {
	Header    string
	Changes   bool
	Commands  []commandView
	Formatted []controllers.Type
}

func viewOf(declared []commands.Command, program controllers.Spec) cellView {
	v := cellView{Header: header, Changes: program.Changes()}

	for _, c := range declared {
		if c.Preview != "" || c.Method.Changes {
			continue
		}

		view := commandView{
			Name:       c.Name,
			Pascal:     rustname.Pascal(c.Name),
			Controller: "crate::controller::" + c.Controller.Name + "Controller",
			Method:     c.Method.Ident,
			Print:      printedLine(c.Line),
			List:       c.Method.Answer != nil && c.Method.Answer.Kind == controllers.List,
			ExitCode:   c.ExitCode,
			Formats:    c.Formatting != nil,
		}

		for _, t := range c.Formatted {
			if !slices.ContainsFunc(v.Formatted, func(other controllers.Type) bool { return other.Name == t.Name }) {
				v.Formatted = append(v.Formatted, t)
			}
		}

		if t, takes := program.Type(c.Method.Input); takes {
			view.Input = strings.Join([]string{"crate", "types", t.Snake, t.Name}, "::")

			if c.Formatting != nil && c.Formatting.SelectedBy != "" {
				selecting, _ := t.Field(c.Formatting.SelectedBy)
				view.SelectedBy = &selecting
			}
		}

		v.Commands = append(v.Commands, view)
	}

	return v
}

func printedLine(line *commands.Line) *lineView {
	if line == nil {
		return nil
	}

	view := &lineView{Format: line.Format}

	for _, value := range line.Values {
		text := value.Field.Ident
		if value.IsEnum {
			text += ".as_str()"
		}

		view.Values = append(view.Values, text)
	}

	return view
}
