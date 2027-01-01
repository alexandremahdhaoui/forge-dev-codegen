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

package restgo

import (
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/repeats"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restclient"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type clientView struct {
	view

	Port     string
	Calls    []callView
	HasLogin bool
	Pauses   string
}

func (v clientView) HasStream() bool {
	return slices.ContainsFunc(v.Calls, func(c callView) bool { return c.Stream })
}

type callView struct {
	ID       string
	Name     string
	Method   string
	Path     string
	Segments []pairView
	Query    []pairView
	Body     string
	Request  string
	Reply    string
	Read     string
	Answer   string
	HasInput bool
	Stream   bool
	Auth     bool
	IsARead  bool
}

type pairView struct {
	Name  string
	Value string
}

func (c callView) Answered() string {
	if c.Stream {
		return "eventstream.Events[" + c.Reply + "]"
	}

	return c.Reply
}

func (c callView) Signature() string {
	return "(ctx context.Context, request " + c.Request + ") (" + c.Answered() + ", error)"
}

func generateClient(spec *restapi.Spec, program controllers.Spec, layout wire.Layout, module string) ([]File, error) {
	if err := layout.RefuseCallsOfAClient(); err != nil {
		return nil, err
	}

	port := portOf(program, layout.Cell)
	types := goname.Word(port) + "types"

	plan, err := restclient.Plan(spec, "types::"+types, func(name string) string { return name })
	if err != nil {
		return nil, err
	}

	if err := plan.RefuseALoginWithoutUUID(program.Login, port); err != nil {
		return nil, err
	}

	w := newWriter(spec, controllers.Spec{Types: typesOf(plan)}, types)
	w.messages, w.checked = plan.Converter.Messages, spec.FieldsThatAClientChecks()

	calls := make([]callView, 0, len(plan.Calls))
	for _, call := range plan.Calls {
		calls = append(calls, w.callOf(call))
	}

	v := clientView{
		view: w.view(module, layout.Cell), Port: port, Calls: calls, HasLogin: plan.HasLogin(), Pauses: repeats.PausesInGo(),
	}

	provided, err := plan.Port(port, "adapter::"+layout.Cell)
	if err != nil {
		return nil, err
	}

	names := []string{"client", "connection_linux", "connection_other", "values"}
	if v.HasStream() {
		names = append(names, "events")
	}

	return emit(v, names, cellmanifest.Manifest{Cell: layout.Cell, Provides: cellmanifest.Provides{
		Ports:    []cellmanifest.Port{provided},
		Adapters: []cellmanifest.Adapter{plan.Adapter(rustname.Snake(port), "Rest", "adapter::"+layout.Cell, port)},
	}})
}

func portOf(program controllers.Spec, cell string) string {
	ports := []string{}
	for _, c := range program.Controllers {
		ports = append(ports, program.PortsOfClients(c)...)
	}

	if program.Login != nil && program.Login.Client != nil {
		ports = append(ports, program.Login.Client.Port)
	}

	at := slices.IndexFunc(ports, func(port string) bool { return goname.Word(port)+"adapter" == cell })
	if at == -1 {
		return goname.Exported(strings.TrimSuffix(cell, suffixOfAClient)) + "Client"
	}

	return ports[at]
}

func typesOf(plan *restclient.Client) []controllers.Type {
	types := []controllers.Type{}

	for _, call := range plan.Calls {
		if call.SendsItsRequest() {
			continue
		}

		fields := make([]wire.Field, 0, len(call.Sources))
		for _, source := range call.Sources {
			fields = append(fields, source.Field)
		}

		types = append(types, typeOf(call.Request.Type, fields))
	}

	for _, name := range slices.Sorted(maps.Keys(plan.Converter.Messages)) {
		types = append(types, typeOf(rustname.Pascal(name), plan.Converter.Messages[name].Fields))
	}

	return types
}

func typeOf(name string, fields []wire.Field) controllers.Type {
	t := controllers.Type{Name: name}
	for _, f := range fields {
		t.Fields = append(t.Fields, controllers.Field{Name: rustname.Snake(f.Name), Ident: f.Ident, Shape: wire.Own(f.Shape)})
	}

	return t
}

func (w *writer) callOf(call restclient.Call) callView {
	v := callView{
		ID: call.ID, Name: goname.Exported(call.ID), Method: call.Method, Path: call.Path, HasInput: len(call.Sources) > 0,
		Request: w.types + "." + call.Request.Type, Reply: w.types + "." + call.Reply.Type,
		Stream: call.Stream, Auth: call.Auth, IsARead: call.IsARead(),
	}

	pairOf := func(name string) pairView {
		return pairView{Name: name, Value: "request." + goname.Exported(rustname.Snake(name))}
	}

	for _, p := range call.Params {
		v.Segments = append(v.Segments, pairOf(p.Name))
	}

	for _, q := range call.Query {
		v.Query = append(v.Query, pairOf(q.Name))
	}

	switch {
	case call.Body == "":
	case call.SendsItsRequest():
		v.Body = w.writtenType(call.Body, call.Request.Type) + "(request)"
	default:
		function := "write" + goname.Exported(call.ID)
		w.addWriter(function, call.Body, call.Request.Type, nil)
		v.Body = function + "(request)"
	}

	if call.Response != "" {
		w.needBody(call.Response)
		v.Answer, v.Read = call.Response, w.readerOfAType(call.Response, call.Reply.Type)
	}

	return v
}
