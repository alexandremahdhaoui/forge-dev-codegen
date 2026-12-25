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
	"go/token"
	"path"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	changesPlace = "internal/controller/changescontroller"
	runPlace     = "internal/adapter/runadapter"
	runTypes     = "internal/types/runtypes"
)

type controllerView struct {
	Header     string
	Name       string
	Package    string
	Imports    []string
	Ports      []portView
	Methods    []methodView
	Changes    bool
	Controls   string
	Run        string
	RunTypes   string
	InputTypes string
}

type portView struct {
	Name  string
	Field string
	Type  string
}

type methodView struct {
	Name    string
	Subject string
	Input   string
	Changes string
	Answer  string
}

func controllerPackage(name string) string { return goname.Word(name) + "controller" }

func controllerPlace(name string) string { return "internal/controller/" + controllerPackage(name) }

func (m methodView) Signature() string {
	arguments := []string{"ctx context.Context"}
	if m.Subject != "" {
		arguments = append(arguments, "subject "+m.Subject)
	}

	if m.Input != "" {
		arguments = append(arguments, "input "+m.Input)
	}

	if m.Changes != "" {
		arguments = append(arguments, "changes *"+m.Changes)
	}

	answer := "error"
	if m.Answer != "" {
		answer = "(" + m.Answer + ", error)"
	}

	return m.Name + "(" + strings.Join(arguments, ", ") + ") " + answer
}

func (m methodView) InputType() string {
	if m.Input == "" {
		return "struct{}"
	}

	return m.Input
}

func (w *writer) addControllers() error {
	for _, c := range w.spec.Controllers {
		view, err := w.viewOfController(c)
		if err != nil {
			return fmt.Errorf("controller %q: %w", c.Name, err)
		}

		place := controllerPlace(c.Name)
		if err := w.render(path.Join(place, filePrefix+"controller.go"), "controller.go.tmpl", view); err != nil {
			return err
		}

		if !view.Changes {
			continue
		}

		if err := w.render(path.Join(place, filePrefix+"changes.go"), "controller_changes.go.tmpl", view); err != nil {
			return err
		}
	}

	if !w.spec.Changes() {
		return nil
	}

	return w.render(path.Join(changesPlace, filePrefix+"changes.go"), "changes.go.tmpl", map[string]string{
		"Header": header, "Run": w.packageOf(runPlace), "RunTypes": w.packageOf(runTypes),
	})
}

func (w *writer) viewOfController(c controllers.Controller) (controllerView, error) {
	view := controllerView{
		Header: header, Name: c.Name, Package: controllerPackage(c.Name),
		Controls: w.packageOf(changesPlace), Run: w.packageOf(runPlace), RunTypes: w.packageOf(runTypes),
	}

	use := w.functions.Command(c.Name)
	text := ""

	if use.Reads {
		view.Ports = append(view.Ports, portView{Name: "Reads", Field: "reads", Type: "runadapter." + c.Name + "Reads"})
	}

	for _, port := range c.Ports {
		field := goname.Unexported(port)
		if token.IsKeyword(field) || use.Reads && field == "reads" {
			return view, fmt.Errorf("port %s: the name has another meaning in the generated struct, choose another name", port)
		}

		view.Ports = append(view.Ports, portView{Name: port, Field: field, Type: adapterPackage(port) + "." + port})
	}

	for _, m := range c.Methods {
		method := methodView{Name: goname.Exported(m.Name)}

		if m.Subject {
			method.Subject = w.typesPackage() + "." + controllers.SubjectType
		}

		if m.Input != "" {
			method.Input = w.typesPackage() + "." + m.Input
		}

		if m.Answer != nil {
			method.Answer = w.goType(*m.Answer)
		}

		if m.Stream != "" {
			method.Answer = "<-chan " + w.typesPackage() + "." + m.Stream
		}

		if m.Changes {
			view.Changes = true
			method.Changes = "runtypes." + c.Name + "Changes"

			if m.Input != "" {
				view.InputTypes = w.packageOf(w.typesPlace())
			}
		}

		text += method.Signature() + "\n"
		view.Methods = append(view.Methods, method)
	}

	for _, port := range view.Ports {
		if port.Name == "Reads" && use.Reads {
			view.Imports = append(view.Imports, w.packageOf(runPlace))

			continue
		}

		view.Imports = append(view.Imports, w.packageOf(adapterPlace(port.Name)))
	}

	if strings.Contains(text, w.typesPackage()+".") {
		view.Imports = append(view.Imports, w.packageOf(w.typesPlace()))
	}

	if view.Changes {
		view.Imports = append(view.Imports, w.packageOf(runTypes))
	}

	return view, nil
}

func settingsFields(use portkinds.CommandUse, keys []string) map[string]string {
	fields := map[string]string{}

	for _, field := range use.Settings {
		for _, key := range keys {
			if rustname.Snake(key) == field {
				fields[goname.Exported(key)] = key
			}
		}
	}

	return fields
}
