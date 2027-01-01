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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	changesPlace = "internal/controller/changescontroller"
	runPlace     = "internal/adapter/runadapter"
	runTypes     = "internal/types/runtypes"

	failureTypes    = "failuretypes"
	placeOfFailures = "internal/types/" + failureTypes
	typeOfFailures  = failureTypes + ".Failures"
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
	HasStores  bool

	ReadOnlyPorts []readOnlyPort
}

type portView struct {
	Name    string
	Type    string
	Given   string
	IsStore bool
}

type methodView struct {
	Name    string
	Action  string
	Subject string
	Input   string
	Changes string
	Answer  string

	Failures   string
	IsReadOnly bool
}

func (v controllerView) HasReadOnlyMethods() bool {
	return len(v.Ports) > 0 && slices.ContainsFunc(v.Methods, func(m methodView) bool { return m.IsReadOnly })
}

func (v controllerView) HasPreview() bool { return v.HasStores && v.Changes }

func (m methodView) Transaction() string {
	switch {
	case m.IsReadOnly:
		return "Run(storeadapter.NewReadOnlyTransaction(), "
	case m.Changes != "":
		return "Run(c.begin().By(" + m.Origin() + "), "
	default:
		return "InTransaction(" + m.Origin() + ", "
	}
}

func controllerPackage(name string) string { return goname.Word(name) + "controller" }

func controllerPlace(name string) string { return "internal/controller/" + controllerPackage(name) }

func (m methodView) Signature() string { return m.signature("ctx context.Context") }

func (m methodView) SignatureWithPorts() string {
	if m.IsReadOnly {
		return m.signature("ctx context.Context", "ports ReadOnlyPorts")
	}

	return m.signature("ctx context.Context", "ports Ports")
}

func (m methodView) Origin() string {
	origin := "storeadapter.Origin{Action: " + configgen.Quote(m.Action)
	if m.Subject != "" {
		origin += ", UserID: subject.Id"
	}

	return origin + "}"
}

func (m methodView) Passes() string {
	passed := ""

	for _, argument := range []struct{ name, kind string }{{"subject", m.Subject}, {"input", m.Input}, {"changes", m.Changes}, {"failures", m.Failures}} {
		if argument.kind != "" {
			passed += ", " + argument.name
		}
	}

	return passed
}

func (m methodView) signature(arguments ...string) string {
	if m.Subject != "" {
		arguments = append(arguments, "subject "+m.Subject)
	}

	if m.Input != "" {
		arguments = append(arguments, "input "+m.Input)
	}

	if m.Changes != "" {
		arguments = append(arguments, "changes *"+m.Changes)
	}

	if m.Failures != "" {
		arguments = append(arguments, "failures *"+m.Failures)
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

		if view.HasReadOnlyMethods() {
			if err := w.addReadOnlyPorts(view.ReadOnlyPorts); err != nil {
				return err
			}
		}

		if !view.Changes {
			continue
		}

		if err := w.render(path.Join(place, filePrefix+"changes.go"), "controller_changes.go.tmpl", view); err != nil {
			return err
		}
	}

	if err := w.addFailures(); err != nil {
		return err
	}

	if !w.spec.Changes() {
		return nil
	}

	return w.render(path.Join(changesPlace, filePrefix+"changes.go"), "changes.go.tmpl", map[string]string{
		"Header": header, "Run": w.packageOf(runPlace), "RunTypes": w.packageOf(runTypes),
	})
}

func (w *writer) addFailures() error {
	switch {
	case !w.spec.FailsAfter():
		return nil
	case w.typesPackage() == failureTypes:
		return fmt.Errorf("the generator writes the package %s for the key failAfter, and the program %s needs a package with the same name for its types, choose another name for the program", failureTypes, w.binary)
	default:
		return w.render(path.Join(placeOfFailures, filePrefix+"failures.go"), "failures.go.tmpl", map[string]string{"Header": header})
	}
}

func (w *writer) viewOfController(c controllers.Controller) (controllerView, error) {
	view := controllerView{
		Header: header, Name: c.Name, Package: controllerPackage(c.Name),
		Controls: w.packageOf(changesPlace), Run: w.packageOf(runPlace), RunTypes: w.packageOf(runTypes),
		ReadOnlyPorts: w.readOnlyPortsOf(c),
	}

	use := w.functions.Command(c.Name)
	text := ""

	if use.Reads {
		reads := "runadapter." + c.Name + "Reads"
		view.Ports = append(view.Ports, portView{Name: "Reads", Type: reads, Given: reads})
	}

	for _, port := range c.Ports {
		if use.Reads && port == "Reads" || port == "ReadOnly" {
			return view, fmt.Errorf("port %s: the name has another meaning in the generated struct, choose another name", port)
		}

		if !w.isStore(port) && adapterPackage(port) == storePackage && len(w.spec.Stores) > 0 {
			return view, fmt.Errorf("port %s: the package %s belongs to the stores, choose another name", port, storePackage)
		}

		added := portView{Name: port, Type: w.packageOfPort(port) + "." + port, Given: w.givenType(port), IsStore: w.isStore(port)}
		view.HasStores = view.HasStores || added.IsStore
		view.Ports = append(view.Ports, added)
	}

	for _, m := range c.Methods {
		method := methodView{Name: goname.Exported(m.Name), Action: c.Name + "." + m.Name, IsReadOnly: w.tool.OnlyReads(c.Name, m.Name)}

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
			method.Answer = eventsOf(w.typesPackage() + "." + m.Stream)
		}

		if m.Changes {
			view.Changes = true
			method.Changes = "runtypes." + c.Name + "Changes"

			if m.Input != "" {
				view.InputTypes = w.packageOf(w.typesPlace())
			}
		}

		if m.FailsAfter {
			method.Failures = typeOfFailures
		}

		text += method.Signature() + "\n"
		view.Methods = append(view.Methods, method)
	}

	for _, port := range view.Ports {
		if port.Name == "Reads" && use.Reads {
			view.Imports = append(view.Imports, w.packageOf(runPlace))

			continue
		}

		if place := w.packageOf(w.placeOfPort(port.Name)); !slices.Contains(view.Imports, place) {
			view.Imports = append(view.Imports, place)
		}
	}

	if strings.Contains(text, w.typesPackage()+".") {
		view.Imports = append(view.Imports, w.packageOf(w.typesPlace()))
	}

	if view.Changes {
		view.Imports = append(view.Imports, w.packageOf(runTypes))
	}

	if strings.Contains(text, typeOfEvents) {
		view.Imports = append(view.Imports, w.packageOf(eventStreamPlace))
	}

	if strings.Contains(text, typeOfFailures) {
		view.Imports = append(view.Imports, w.packageOf(placeOfFailures))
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
