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
	"path"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type readOnlyPort struct {
	Header    string
	Name      string
	Port      string
	Package   string
	Place     string
	Imports   []string
	Methods   []readingMethod
	IsWrapped bool
}

type readingMethod struct{ Signature string }

func (m readingMethod) Call() string {
	name, rest, _ := strings.Cut(m.Signature, "(")
	arguments, _, _ := strings.Cut(rest, ")")
	names := strings.Split(arguments, ", ")

	for i, argument := range names {
		names[i], _, _ = strings.Cut(argument, " ")
	}

	return name + "(" + strings.Join(names, ", ") + ")"
}

func (p readOnlyPort) Type() string {
	if p.IsWrapped {
		return p.Package + "." + p.Port + "ReadOnly"
	}

	return p.Package + "." + p.Port
}

func (w *writer) isReadOnly(controller, method string) bool {
	return slices.ContainsFunc(w.tool.Commands, func(c cellmanifest.Command) bool {
		return c.ReadOnly && c.Calls == controller+"."+method
	})
}

func (w *writer) readsOfStore(port string, view storeView) {
	methods := []readingMethod{{Signature: "Get(ctx context.Context, " + view.KeyArgument + " string) (*" + view.Row + ", error)"}}
	for _, lookup := range view.Lookups {
		methods = append(methods, readingMethod{Signature: lookup.Signature()})
	}

	w.reading[port] = readOnlyPort{Port: port, Package: storePackage, Place: storePlace, Imports: []string{view.Types}, Methods: methods, IsWrapped: true}
}

func (w *writer) readsOfFeed(view feedView) {
	w.reading[view.Port] = readOnlyPort{
		Port: view.Port, Package: view.Package, Place: adapterPlace(view.Port), Imports: []string{view.Types}, IsWrapped: true,
		Methods: []readingMethod{{Signature: "Subscribe(ctx context.Context, key string) (<-chan " + view.Event + ", error)"}},
	}
}

func (w *writer) readsOfCommand(controller string) (readOnlyPort, bool) {
	port := readOnlyPort{Port: controller + "Reads", Package: path.Base(runPlace), Place: runPlace, Imports: []string{w.packageOf(runTypes)}}

	readsDocuments := false

	for _, function := range w.functions.GoReads(controller, w.typesPackage()) {
		if commands.OnlyReads(function.Kind) {
			port.Methods = append(port.Methods, readingMethod{Signature: function.Signature})
			readsDocuments = readsDocuments || strings.Contains(function.Signature, w.typesPackage()+".")
		} else {
			port.IsWrapped = true
		}
	}

	if readsDocuments {
		port.Imports = append(port.Imports, w.packageOf(w.typesPlace()))
	}

	return port, len(port.Methods) > 0
}

func (w *writer) readOnlyPortsOf(c controllers.Controller) []readOnlyPort {
	ports := []readOnlyPort{}

	if reads, isCallable := w.readsOfCommand(c.Name); isCallable {
		reads.Name = "Reads"
		ports = append(ports, reads)
	}

	for _, name := range c.Ports {
		if port, reads := w.reading[name]; reads {
			port.Name = name
			ports = append(ports, port)
		}
	}

	return ports
}

func (w *writer) addReadOnlyPorts(ports []readOnlyPort) error {
	for _, port := range ports {
		place := path.Join(port.Place, filePrefix+rustname.Snake(port.Port)+"_read_only.go")

		if !port.IsWrapped || slices.ContainsFunc(w.files, func(f File) bool { return f.Path == place }) {
			continue
		}

		port.Header = header
		if err := w.render(place, "read_only.go.tmpl", port); err != nil {
			return err
		}
	}

	return nil
}
