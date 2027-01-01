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
	"maps"
	"path"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

func (w *writer) addClient(cell string, provides cellmanifest.Provides) error {
	if len(provides.Ports) != 1 || len(provides.Adapters) != 1 {
		return fmt.Errorf("cell %s has no client, generate it with rest-go", cell)
	}

	port := provides.Ports[0]
	if adapterPackage(port.Trait) != path.Base(cell) {
		return fmt.Errorf("cell %s has a client for the port %s, build the cell again", cell, port.Trait)
	}

	if err := w.addJSONValues(); err != nil {
		return err
	}

	messages := goname.Word(port.Trait) + "types"
	place := path.Join("internal/types", messages)

	if err := w.render(path.Join(place, filePrefix+"types.go"), "types.go.tmpl", map[string]any{"Header": header, "Package": messages, "Types": typesOfClient(port)}); err != nil {
		return err
	}

	w.readsOfClient(port, messages, w.packageOf(place))
	w.injectIntoClient(port, messages, w.packageOf(place))

	w.ports = append(w.ports, port)
	w.provide(adapterPackage(port.Trait), provides.Adapters[0])

	return nil
}

func typesOfClient(port cellmanifest.Port) []typeView {
	views := map[string]typeView{}
	add := func(message cellmanifest.Message) {
		view := typeView{Name: message.Type}
		for _, field := range message.Fields {
			view.Fields = append(view.Fields, typeField{Name: goname.Exported(field.Name), Type: goTypeOf(field)})
		}

		views[message.Type] = view
	}

	for _, message := range port.Messages {
		add(message)
	}

	for _, rpc := range port.Rpcs {
		add(rpc.Request)
		add(rpc.Reply)
	}

	types := make([]typeView, 0, len(views))
	for _, name := range slices.Sorted(maps.Keys(views)) {
		types = append(types, views[name])
	}

	return types
}

func goTypeOf(field cellmanifest.Field) string {
	scalars := map[string]string{"string": "string", "int64": "int64", "double": "float64", "bool": "bool"}

	spelled := field.Message
	if field.Kind == cellmanifest.FieldKindScalar {
		spelled = scalars[field.Scalar]
	}

	switch {
	case field.Repeated:
		spelled = "[]" + spelled
	case field.Keyed:
		spelled = "map[string]" + spelled
	}

	for _, canBeMissing := range []bool{field.Optional, field.Nullable} {
		if canBeMissing {
			spelled = "*" + spelled
		}
	}

	return spelled
}

func methodOfRpc(rpc cellmanifest.Rpc, messages string) readingMethod {
	reply := messages + "." + rpc.Reply.Type
	if rpc.Stream {
		reply = eventsOf(reply)
	}

	return readingMethod{Signature: goname.Exported(rpc.Name) + "(ctx context.Context, request " + messages + "." + rpc.Request.Type + ") (" + reply + ", error)"}
}

func (w *writer) readsOfClient(port cellmanifest.Port, messages, imported string) {
	view := readOnlyPort{Port: port.Trait, Package: adapterPackage(port.Trait), Place: adapterPlace(port.Trait), Imports: []string{imported}}

	for _, rpc := range port.Rpcs {
		if !rpc.ReadOnly {
			view.IsWrapped = true

			continue
		}

		view.Methods = append(view.Methods, methodOfRpc(rpc, messages))

		if rpc.Stream {
			view.Imports = append(view.Imports, w.packageOf(eventStreamPlace))
		}
	}

	slices.Sort(view.Imports)
	view.Imports = slices.Compact(view.Imports)

	if len(view.Methods) > 0 {
		w.reading[port.Trait] = view
	}
}

func refuseMissingClients(spec controllers.Spec, cells []string) error {
	for _, c := range spec.Controllers {
		for _, port := range spec.PortsOfClients(c) {
			if !slices.Contains(cells, "adapter/"+adapterPackage(port)) {
				return refusal.In(refusal.Controllers, fmt.Errorf(
					"controller %q: port %s is not declared, give the entry a kind, or add the cell of a client such as %s", c.Name, port, exampleOfAClient,
				), "controllers", c.Name, "ports")
			}
		}
	}

	return nil
}
