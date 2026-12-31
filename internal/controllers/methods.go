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

package controllers

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	Authentication      = "Authentication"
	AuthenticationTrait = Authentication + "Controller"
)

var methodsOfRust = []string{"asRef", "clone", "drop", "into", "new", "toOwned", "tryInto"}

var reservedControllers = map[string]string{
	Authentication:  "the generator writes the controller that checks a login",
	"Changes":       "the generator writes the controller that performs a list of changes",
	"Formatting":    "the generator writes the controller that chooses the format of an answer",
	"Observability": "the generator writes the controller that records the metrics and traces of a server",
	"Outbox":        "the generator writes the controller that sends the events of a server",
	"State":         "the generator writes the controller that repairs a stopped run",
}

type Controller struct {
	Name      string
	Snake     string
	Ports     []string
	Functions []portkinds.CommandPort
	Methods   []Method
}

type Method struct {
	Name    string
	Ident   string
	Subject bool
	Input   string
	Answer  *Shape
	Stream  string
	Changes bool

	FailsAfter bool
}

type Login struct {
	Adapters []string
	Client   *crateports.ClientDecl
}

type declaredController struct {
	Ports   []json.RawMessage          `json:"ports"`
	Methods map[string]json.RawMessage `json:"methods"`
}

type declaredMethod struct {
	Subject bool            `json:"subject"`
	Input   string          `json:"input"`
	Answer  json.RawMessage `json:"answer"`
	Stream  string          `json:"stream"`
	Changes bool            `json:"changes"`

	FailsAfter bool `json:"failAfter"`
}

type declaredLogin struct {
	Adapters []string       `json:"adapters"`
	Spec     map[string]any `json:"spec"`
}

func (s *Spec) Traits(calls []string) ([]string, error) {
	traits := []string{}

	for _, call := range calls {
		controller, method, err := s.Call(call)
		if err != nil {
			return nil, err
		}

		traits = append(traits, controller.Name+"Controller")

		if method.Subject {
			traits = append(traits, AuthenticationTrait)
		}
	}

	slices.Sort(traits)

	return slices.Compact(traits), nil
}

func (s *Spec) anyMethod(holds func(Method) bool) bool {
	return slices.ContainsFunc(s.Controllers, func(c Controller) bool { return slices.ContainsFunc(c.Methods, holds) })
}

func (s *Spec) NeedsSubject() bool {
	return s.anyMethod(func(m Method) bool { return m.Subject })
}

func (s *Spec) Changes() bool {
	return s.anyMethod(func(m Method) bool { return m.Changes })
}

func (s *Spec) FailsAfter() bool {
	return s.anyMethod(func(m Method) bool { return m.FailsAfter })
}

func (s *Spec) RefuseAFailureAfterTheAnswer(calls []string) error {
	for _, call := range calls {
		if _, method, _ := s.Call(call); method.FailsAfter {
			return fmt.Errorf("it calls %s, which carries failAfter: true, and only a command gives an answer together with a failure", call)
		}
	}

	return nil
}

func (s *Spec) Functions(tool string) (portkinds.CommandPorts, error) {
	kinds, err := portkinds.Embedded()
	if err != nil {
		return portkinds.CommandPorts{}, fmt.Errorf("loading the port kinds: %w", err)
	}

	cell := portkinds.CommandCell{Tool: tool, Parameters: s.settingsForPorts()}
	for _, c := range s.Controllers {
		cell.Commands = append(cell.Commands, portkinds.Command{Name: c.Name, Ports: c.Functions})
	}

	return kinds.ResolveCommands(string(s.language), cell)
}

func (s *Spec) readControllers(d document) error {
	kinds, err := portkinds.Embedded()
	if err != nil {
		return fmt.Errorf("loading the port kinds: %w", err)
	}

	names := slices.Sorted(maps.Keys(d.Controllers))
	declared := map[string]layoutports.Spec{}

	for _, name := range names {
		c, err := s.controllerOf(name, d.Controllers[name], kinds, declared)
		if err != nil {
			return refusal.At(fmt.Errorf("controller %q: %w", name, err), "controllers", name)
		}

		s.Controllers = append(s.Controllers, c)
	}

	if err := refuseEqualNames(names); err != nil {
		return refusal.At(fmt.Errorf("controllers: %w", err), "controllers")
	}

	schemas := s.schemas()

	for _, name := range slices.Sorted(maps.Keys(declared)) {
		if err := s.addDeclaredPort(declared[name], kinds, schemas); err != nil {
			return refusal.At(err, d.pathOfPort(name)...)
		}
	}

	return nil
}

func (s *Spec) addDeclaredPort(declared layoutports.Spec, kinds portkinds.Table, schemas map[string]portkinds.Schema) error {
	ownKinds := map[string]func(layoutports.Spec) error{ConcreteKind: s.addConcretePort, ParallelKind: s.addParallelPort, ToolKind: s.addToolPort}
	if add, isOwn := ownKinds[declared.Kind]; isOwn {
		return add(declared)
	}

	if _, known := kinds.Kind(declared.Kind); !known && declared.Kind != "" {
		names := slices.AppendSeq(kinds.WrittenIn(string(s.language)).Names(), maps.Keys(ownKinds))
		slices.Sort(names)

		return fmt.Errorf("port %q is of kind %q, the kinds are %s", declared.Name, declared.Kind, list(names))
	}

	port, err := kinds.Resolve(string(s.language), declared, s.settingsForPorts(), schemas)
	if err != nil {
		return err
	}

	s.KindPorts = append(s.KindPorts, port)

	return nil
}

func (d document) pathOfPort(name string) []any {
	for _, controller := range slices.Sorted(maps.Keys(d.Controllers)) {
		var c declaredController
		if json.Unmarshal(d.Controllers[controller], &c) != nil {
			continue
		}

		declares := func(raw json.RawMessage) bool {
			var port layoutports.Spec

			return json.Unmarshal(raw, &port) == nil && port.Name == name && !port.NamesAForeignPort()
		}

		if i := slices.IndexFunc(c.Ports, declares); i >= 0 {
			return []any{"controllers", controller, "ports", i}
		}
	}

	return []any{"controllers"}
}

func (s *Spec) controllerOf(name string, raw json.RawMessage, kinds portkinds.Table, declared map[string]layoutports.Spec) (Controller, error) {
	if err := checkPascalCase(name); err != nil {
		return Controller{}, err
	}

	if reason, reserved := reservedControllers[name]; reserved {
		return Controller{}, fmt.Errorf("the name is reserved, %s", reason)
	}

	if strings.HasSuffix(name, "Controller") {
		return Controller{}, fmt.Errorf("the generator adds the word Controller, so remove it from the name")
	}

	var d declaredController
	if err := configgen.Decode(raw, &d); err != nil {
		return Controller{}, err
	}

	c := Controller{Name: name, Snake: rustname.Snake(name)}

	for i, port := range d.Ports {
		if err := c.addPort(port, kinds, declared); err != nil {
			return Controller{}, refusal.At(fmt.Errorf("port %d: %w", i, err), "ports", i)
		}
	}

	use, err := kinds.UseOf(string(s.language), c.Functions, s.settingsForPorts())
	if err != nil {
		return Controller{}, refusal.At(err, "ports")
	}

	if len(d.Methods) == 0 {
		return Controller{}, fmt.Errorf("it has no methods, a controller has at least one method")
	}

	names := slices.Sorted(maps.Keys(d.Methods))

	for _, method := range names {
		m, err := s.methodOf(method, d.Methods[method], use)
		if err != nil {
			return Controller{}, refusal.At(fmt.Errorf("method %q: %w", method, err), "methods", method)
		}

		c.Methods = append(c.Methods, m)
	}

	if use.Changes && !slices.ContainsFunc(c.Methods, func(m Method) bool { return m.Changes }) {
		return Controller{}, fmt.Errorf("a port changes something and no method carries changes: true")
	}

	return c, refuseEqualNames(names)
}

func (c *Controller) addPort(raw json.RawMessage, kinds portkinds.Table, declared map[string]layoutports.Spec) error {
	if kind, _ := kinds.Kind(kindOf(raw)); kind.IsFunction() {
		var port portkinds.CommandPort
		if err := configgen.Decode(raw, &port); err != nil {
			return err
		}

		c.Functions = append(c.Functions, port)

		return nil
	}

	var port layoutports.Spec
	if err := json.Unmarshal(raw, &port); err != nil {
		return err
	}

	if err := checkPascalCase(port.Name); err != nil {
		return fmt.Errorf("%q: %w", port.Name, err)
	}

	if slices.Contains(c.Ports, port.Name) {
		return fmt.Errorf("%s is listed twice", port.Name)
	}

	c.Ports = append(c.Ports, port.Name)

	if port.NamesAForeignPort() {
		return nil
	}

	if endsLikeAStorePort(port.Name) {
		return fmt.Errorf("%s ends like a port of a store, choose another name", port.Name)
	}

	if known, seen := declared[port.Name]; seen && !reflect.DeepEqual(known, port) {
		return fmt.Errorf("%s is declared a second time with other settings, declare it once and list only its name in the other controllers", port.Name)
	}

	declared[port.Name] = port

	return nil
}

func kindOf(raw json.RawMessage) string {
	var entry map[string]any
	if json.Unmarshal(raw, &entry) != nil {
		return ""
	}

	kind, _ := entry["kind"].(string)

	return kind
}

func endsLikeAStorePort(name string) bool {
	return strings.HasSuffix(name, StoreSuffix) || strings.HasSuffix(name, SubscribeSuffix)
}

func (s *Spec) methodOf(name string, raw json.RawMessage, use portkinds.CommandUse) (Method, error) {
	if err := checkCamelCase(name); err != nil {
		return Method{}, err
	}

	if slices.Contains(methodsOfRust, name) {
		return Method{}, fmt.Errorf("the name is reserved, Rust or the generator has a function with this name")
	}

	var d declaredMethod
	if err := configgen.Decode(raw, &d); err != nil {
		return Method{}, err
	}

	m := Method{Name: name, Ident: rustname.RustIdent(name), Subject: d.Subject, Input: d.Input, Stream: d.Stream, Changes: d.Changes, FailsAfter: d.FailsAfter}

	for _, message := range []struct{ key, name string }{{"input", d.Input}, {"stream", d.Stream}} {
		if message.name == "" {
			continue
		}

		if err := s.checkMessage(message.key, message.name); err != nil {
			return Method{}, err
		}
	}

	if d.Answer != nil {
		answer, err := s.answerOf(d.Answer, use.Schemas)
		if err != nil {
			return Method{}, err
		}

		m.Answer = &answer
	}

	switch {
	case m.Subject && m.Changes:
		return Method{}, fmt.Errorf("it carries subject and changes, only a command shows a list of changes, and a command has no ticket")
	case m.Answer != nil && m.Stream != "":
		return Method{}, fmt.Errorf("it carries answer and stream, a method gives one of them")
	case m.Changes && (m.Answer != nil || m.Stream != ""):
		return Method{}, fmt.Errorf("it changes something and answers, the driver prints the list of changes instead of an answer")
	case m.Changes && m.FailsAfter:
		return Method{}, fmt.Errorf("it carries changes: true and failAfter: true, and the list of changes has the function for a failure already, so remove failAfter")
	case m.Subject && m.FailsAfter:
		return Method{}, fmt.Errorf("it carries subject and failAfter: true, only a command prints an answer together with a failure, and a command has no ticket")
	case m.Stream != "" && m.FailsAfter:
		return Method{}, fmt.Errorf("it carries stream and failAfter: true, only a command prints an answer together with a failure, and a command prints no stream")
	case m.Changes && !use.Changes:
		return Method{}, fmt.Errorf("it carries changes: true and no port of the controller changes something")
	default:
		return m, nil
	}
}

func (s *Spec) checkMessage(key, name string) error {
	t, known := s.Type(name)
	if !known {
		return fmt.Errorf("%s %s is not a type, the types are %s", key, name, s.typeNames())
	}

	if t.IsEnum() {
		return fmt.Errorf("%s %s is an enum, a method takes and gives a type with fields", key, name)
	}

	return nil
}

func (s *Spec) answerOf(raw json.RawMessage, schemas []string) (Shape, error) {
	shape, err := shapeOf(raw)
	if err != nil {
		return Shape{}, fmt.Errorf("answer: %w", err)
	}

	if shape.Kind == Boolean {
		return shape, nil
	}

	message := shape
	if shape.Kind == List {
		message = *shape.Item
	}

	if message.Kind != Named {
		return Shape{}, fmt.Errorf("answer is %s, a method answers a name below types, a list of one or boolean", shape)
	}

	if _, own := s.Type(message.Type); own || len(schemas) == 0 {
		return shape, s.checkMessage("answer", message.Type)
	}

	if !slices.Contains(schemas, message.Type) {
		return Shape{}, fmt.Errorf("answer %s is not a type, the types are %s, and the only schemas that a method answers are those that its controller reads from files, here %s",
			message.Type, s.typeNames(), list(schemas))
	}

	return shape, nil
}

func (s *Spec) schemas() map[string]portkinds.Schema {
	schemas := map[string]portkinds.Schema{}

	for _, t := range s.Types {
		if t.IsEnum() {
			continue
		}

		schema := portkinds.Schema{Name: t.Name}

		for _, f := range t.Fields {
			shape, optional := f.Shape, f.Shape.Kind == Optional
			for shape.Kind == Optional {
				shape = *shape.Item
			}

			schema.Properties = append(schema.Properties, portkinds.Property{
				Name: f.Name, Field: f.Ident, Type: string(shape.Kind), Optional: optional,
			})
		}

		schemas[t.Name] = schema
	}

	return schemas
}

func (s *Spec) readLogin(d document) error {
	if d.Login == nil {
		if s.NeedsSubject() {
			return fmt.Errorf("a method carries subject: true and login is missing, login names the adapters that check a ticket")
		}

		return nil
	}

	if !s.NeedsSubject() {
		return refusal.At(fmt.Errorf("login: no method carries subject: true, so nothing would check a ticket"), "login")
	}

	login, err := loginOf(d.Login)
	if err != nil {
		return refusal.At(fmt.Errorf("login: %w", err), "login")
	}

	s.Login = login

	return nil
}

func loginOf(raw json.RawMessage) (*Login, error) {
	kinds := []string{crateports.ClientAdapterKind, crateports.SecretAdapterKind}

	var d declaredLogin
	if err := configgen.Decode(raw, &d); err != nil {
		return nil, err
	}

	if len(d.Adapters) == 0 {
		return nil, fmt.Errorf("it names no adapters, adapters is a list of %s", list(kinds))
	}

	if err := checkAdapters(d.Adapters, kinds); err != nil {
		return nil, err
	}

	login := &Login{Adapters: d.Adapters}

	for _, setting := range slices.Sorted(maps.Keys(d.Spec)) {
		if setting != crateports.ClientAdapterKind {
			return nil, fmt.Errorf("its spec holds the setting %q, the only setting is %s", setting, crateports.ClientAdapterKind)
		}

		client, err := crateports.ReadClientBlock(crateports.TicketVerifierPort, d.Spec[setting])
		if err != nil {
			return nil, err
		}

		login.Client = client
	}

	return login, crateports.CheckClientKinds(crateports.TicketVerifierPort, login.Adapters, login.Client)
}

func (s *Spec) PortsOfClients(c Controller) []string {
	return slices.DeleteFunc(slices.Clone(c.Ports), s.declaresPort)
}

func (s *Spec) declaresPort(name string) bool {
	ofAStore := func(store Store) bool {
		return store.Name == name || store.Publishes != nil && store.Publishes.Port() == name
	}

	return slices.ContainsFunc(s.Stores, ofAStore) ||
		slices.ContainsFunc(s.ConcretePorts, func(port ConcretePort) bool { return port.Name == name }) ||
		slices.ContainsFunc(s.ToolPorts, func(port ToolPort) bool { return port.Name == name }) ||
		slices.ContainsFunc(s.ParallelPorts, func(port ParallelPort) bool { return port.Name == name }) ||
		slices.ContainsFunc(s.KindPorts, func(port portkinds.Port) bool { return port.Name == name })
}

func (s *Spec) checkConsumers() error {
	consumed := []string{}

	for _, c := range s.Controllers {
		consumed = append(consumed, c.Ports...)

		for _, port := range s.PortsOfClients(c) {
			if endsLikeAStorePort(port) {
				return refusal.At(fmt.Errorf("controller %q: port %s is not declared, the stores are %s", c.Name, port, namesOf(s.Stores, func(store Store) string { return store.Name })), "controllers", c.Name, "ports")
			}
		}
	}

	for _, store := range s.Stores {
		if !slices.Contains(consumed, store.Name) {
			return refusal.At(fmt.Errorf("store %q: no controller lists it below ports", store.Name), "stores", store.Name)
		}

		if store.Publishes != nil && !slices.Contains(consumed, store.Publishes.Port()) {
			return refusal.At(fmt.Errorf("store %q: it publishes %s and no controller lists the port %s", store.Name, store.Publishes.Event, store.Publishes.Port()), "stores", store.Name)
		}
	}

	return nil
}
