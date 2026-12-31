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

package restclient

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const DefaultBaseURL = "http://127.0.0.1:8080"

type Client struct {
	Converter *wire.Converter
	Calls     []Call

	spec     *restapi.Spec
	module   string
	requests map[string]cellmanifest.Message
}

type Call struct {
	restapi.Operation

	Request cellmanifest.Message
	Reply   cellmanifest.Message
	Sources []wire.Source
}

func Plan(spec *restapi.Spec, module string, path func(typeName string) string) (*Client, error) {
	c := &Client{Converter: wire.Mirror(spec.Messages(), path), spec: spec, module: module, requests: map[string]cellmanifest.Message{}}
	mistakes := []error{}

	for _, op := range spec.Operations {
		if err := c.add(op); err != nil {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("operation %s: %w", op.ID, err), op.Place()...))
		}
	}

	return c, errors.Join(mistakes...)
}

func (c *Client) add(op restapi.Operation) error {
	sources, err := c.spec.Sources(op, func(_, ident string) string { return "request." + ident })
	if err != nil {
		return err
	}

	call := Call{Operation: op, Sources: sources}
	if call.Request, err = c.requestOf(op, sources); err != nil {
		return err
	}

	if op.Response == "" {
		call.Reply = cellmanifest.Message{Type: rustname.Pascal(op.ID) + "Reply", Module: c.module}
		err = c.claim(call.Reply)
	} else {
		if err := c.spec.RefuseUncheckedAnswer(op); err != nil {
			return err
		}

		call.Reply, err = c.messageOf(op.Response)
	}

	c.Calls = append(c.Calls, call)

	return err
}

func (c *Client) requestOf(op restapi.Operation, sources []wire.Source) (cellmanifest.Message, error) {
	if takesOnlyItsBody(op) {
		return c.messageOf(op.Body)
	}

	request := cellmanifest.Message{Type: rustname.Pascal(op.ID) + "Request", Module: c.module}

	for _, s := range sources {
		if err := addField(&request, s.Name, s.Shape); err != nil {
			return request, err
		}
	}

	return request, c.claim(request)
}

func takesOnlyItsBody(op restapi.Operation) bool {
	return op.Body != "" && len(op.Params)+len(op.Query) == 0
}

func (c Call) SendsItsRequest() bool { return takesOnlyItsBody(c.Operation) }

func (c *Client) claim(message cellmanifest.Message) error {
	for name := range c.Converter.Messages {
		if rustname.Pascal(name) == message.Type && c.isReached(name) {
			same := fmt.Errorf("the generator writes the message %s, and components.schemas has a schema with this name, rename the schema", message.Type)

			return refusal.In(refusal.OpenAPI, same, "components", "schemas", name)
		}
	}

	if _, taken := c.requests[message.Type]; taken {
		return fmt.Errorf("two operations give the message %s", message.Type)
	}

	c.requests[message.Type] = message

	return nil
}

func (c *Client) isReached(schema string) bool {
	reached := map[string]bool{}

	for _, op := range c.spec.Operations {
		if op.Response != "" {
			c.reach(wire.Shape{Kind: controllers.Named, Type: op.Response}, reached)
		}

		if takesOnlyItsBody(op) {
			c.reach(wire.Shape{Kind: controllers.Named, Type: op.Body}, reached)
		}

		for _, f := range c.Converter.Messages[op.Body].Fields {
			c.reach(f.Shape, reached)
		}
	}

	return reached[schema]
}

func (c *Client) reach(s wire.Shape, reached map[string]bool) {
	if s.Item != nil {
		c.reach(*s.Item, reached)

		return
	}

	if s.Kind != controllers.Named || reached[s.Type] {
		return
	}

	reached[s.Type] = true

	for _, f := range c.Converter.Messages[s.Type].Fields {
		c.reach(f.Shape, reached)
	}
}

func (c *Client) messageOf(schema string) (cellmanifest.Message, error) {
	message := cellmanifest.Message{Type: rustname.Pascal(schema), Module: c.module}

	for _, f := range c.Converter.Messages[schema].Fields {
		if err := addField(&message, f.Name, f.Shape); err != nil {
			return message, refusal.In(refusal.OpenAPI, fmt.Errorf("schema %s: %w", schema, err), "components", "schemas", schema, "properties", f.Name)
		}
	}

	return message, nil
}

func addField(message *cellmanifest.Message, name string, s wire.Shape) error {
	f := cellmanifest.Field{Name: rustname.Snake(name), Number: len(message.Fields) + 1, Kind: cellmanifest.FieldKindScalar}

	declared := s

	for _, layer := range []*bool{&f.Optional, &f.Nullable} {
		if s.Kind == controllers.Optional {
			*layer = true
			s = *s.Item
		}
	}

	if s.Kind == controllers.List || s.Kind == controllers.Map {
		f.Repeated, f.Keyed = s.Kind == controllers.List, s.Kind == controllers.Map
		s = *s.Item
	}

	switch s.Kind {
	case controllers.String:
		f.Scalar = "string"
	case controllers.Integer:
		f.Scalar = "int64"
	case controllers.Number:
		f.Scalar = "double"
	case controllers.Boolean:
		f.Scalar = "bool"
	case controllers.Named:
		f.Kind, f.Message = cellmanifest.FieldKindMessage, rustname.Pascal(s.Type)
	default:
		return fmt.Errorf("the field %q is %s, a message of a client holds texts, numbers, booleans, messages and lists and maps of them", name, declared)
	}

	message.Fields = append(message.Fields, f)

	return nil
}

func (c *Client) RefuseALoginWithoutUUID(login *controllers.Login, port string) error {
	if login == nil || login.Client == nil || login.Client.Port != port {
		return nil
	}

	at := slices.IndexFunc(c.Calls, func(call Call) bool { return call.ID == login.Client.Rpc })
	if at == -1 {
		return nil
	}

	schema := c.Calls[at].Response

	for _, f := range c.spec.FieldsByType()[schema] {
		if rustname.Snake(f.Name) != login.Client.Reply[crateports.IDOfTheUser] || f.Type.Kind != "string" || f.Type.Bounds.Format == "uuid" {
			continue
		}

		return refusal.In(refusal.OpenAPI, fmt.Errorf("schema %s: the login takes the id of the user from %s, and an event names a user only by UUID. Add format: uuid to this property",
			schema, f.Name), "components", "schemas", schema, "properties", f.Name)
	}

	return nil
}

func (c *Client) Port(name, module string) (cellmanifest.Port, error) {
	port := cellmanifest.Port{Trait: name, Module: module}
	isDirect := map[string]bool{}

	for _, call := range c.Calls {
		isDirect[call.Request.Type], isDirect[call.Reply.Type] = true, true
		port.Rpcs = append(port.Rpcs, cellmanifest.Rpc{
			Name: call.ID, Request: call.Request, Reply: call.Reply, Stream: call.Stream, ReadOnly: call.Method == http.MethodGet,
		})
	}

	for _, schema := range slices.Sorted(maps.Keys(c.Converter.Messages)) {
		if isDirect[rustname.Pascal(schema)] || !c.isReached(schema) {
			continue
		}

		message, err := c.messageOf(schema)
		if err != nil {
			return port, err
		}

		port.Messages = append(port.Messages, message)
	}

	return port, nil
}

func (c *Client) Adapter(name, typeName, module, port string) cellmanifest.Adapter {
	adapter := cellmanifest.Adapter{
		Name: name, Type: typeName, Module: module, Implements: port,
		Config: map[string]cellmanifest.ConfigField{
			"base_url":                  {Type: cellmanifest.FieldTypeString, Default: DefaultBaseURL, Description: "The base url the " + name + " calls"},
			cellmanifest.TimeLimitField: cellmanifest.TimeLimit(name),

			cellmanifest.MaxConcurrentCallsField: cellmanifest.MaxConcurrentCalls(name),
		},
	}

	for _, call := range c.Calls {
		adapter.Operations = append(adapter.Operations, cellmanifest.Operation{Name: call.ID, MayBeRepeated: call.IsARead()})
	}

	if c.HasLogin() {
		adapter.Ports = []string{crateports.TokenSourcePort}
	}

	return adapter
}

func (c *Client) HasLogin() bool {
	return slices.ContainsFunc(c.spec.Operations, func(op restapi.Operation) bool { return op.Auth })
}
