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
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type toolPort struct {
	concreteView

	Client   string
	Texts    string
	Logs     string
	Program  string
	Failures []string
	Calls    []toolCall

	*jsonTypes

	JSONValues string
}

type toolCall struct {
	concreteMethod

	Inputs []jsonField
	Read   string
}

func (w *writer) addToolPorts() error {
	for _, declared := range w.spec.ToolPorts {
		if err := w.addToolPort(declared); err != nil {
			return fmt.Errorf("%s port %q: %w", controllers.ToolKind, declared.Name, err)
		}
	}

	return nil
}

func (w *writer) addToolPort(declared controllers.ToolPort) error {
	if declared.Name == reservedPort {
		return errReservedPort
	}

	user := fmt.Sprintf("the port kind %s", controllers.ToolKind)
	if err := gomodule.CheckLibraries(w.srcDir, user, "golang.org/x/sys"); err != nil {
		return err
	}

	adapter := controllers.ConcreteAdapter{Name: controllers.ToolAdapter, Config: declared.Config}

	view, err := withProgramVersion(viewOfAdapter(adapter))
	if err != nil {
		return err
	}

	port := toolPort{
		concreteView: concreteView{
			Header: header, Package: adapterPackage(declared.Name), Port: declared.Name, Types: w.packageOf(w.typesPlace()), Adapter: view,
		},
		Client: w.binary, Texts: w.packageOf("internal/util/texts"), Logs: w.packageOf(logsPlace), Program: goname.Exported(declared.Program),
		Failures:  []string{"NotStarted", "NoTool", "Refused", "TooSlow", "Ended", "WrongAnswer"},
		jsonTypes: w.newJSONTypes(), JSONValues: w.packageOf(jsonValuesPlace),
	}

	for _, tool := range declared.Tools {
		call := toolCall{concreteMethod: w.methodOf(tool)}

		for i, argument := range tool.Takes {
			call.Inputs = append(call.Inputs, port.written(argument.Name, call.Takes[i].Name, argument.Shape))
		}

		switch {
		case tool.Answers == nil:
		case tool.Answers.Kind == controllers.String:
			call.Read = "answer.text()"
		default:
			call.Read = "typedAnswer(answer, " + port.read(*tool.Answers) + ")"
		}

		port.ReadsTypes = port.ReadsTypes || strings.Contains(call.Signature(), w.typesPackage()+".")
		port.Methods = append(port.Methods, call.concreteMethod)
		port.Calls = append(port.Calls, call)
	}

	if err := w.addJSONValues(); err != nil {
		return err
	}

	place := adapterPlace(declared.Name)

	for file, template := range map[string]string{"port": "tool_port", controllers.ToolAdapter: "tool_adapter", "tool_calls": "tool_calls"} {
		if err := w.render(path.Join(place, filePrefix+file+".go"), template+".go.tmpl", port); err != nil {
			return err
		}
	}

	w.ports = append(w.ports, cellmanifest.Port{Trait: declared.Name, Module: "port"})
	w.provideAdapter(declared.Name, adapter, port.concreteView, declared.Operations()...)
	w.passProgramVersion(declared.Name, adapter.Name)

	return nil
}

func (p toolPort) UsesJSONValues() bool {
	uses := func(value string) bool { return strings.Contains(value, "jsonvalues.") }
	usesOneOf := func(fields []jsonField) bool {
		return slices.ContainsFunc(fields, func(f jsonField) bool { return uses(f.Value) })
	}

	return len(p.Reads) > 0 ||
		slices.ContainsFunc(p.Writes, func(t jsonType) bool { return usesOneOf(t.Fields) }) ||
		slices.ContainsFunc(p.Calls, func(c toolCall) bool { return uses(c.Read) || usesOneOf(c.Inputs) })
}
