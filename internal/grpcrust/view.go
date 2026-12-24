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

package grpcrust

import (
	"fmt"
	"sort"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/taxonomy"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type fieldView struct {
	Ident    string
	CoreType string
	PbType   string
	ToCore   string
	ToPb     string
}

type messageView struct {
	Name    string
	Binding string
	Fields  []fieldView
}

const (
	messageBinding = "v"
	ignoredBinding = "_"
)

type rpcView struct {
	Ident      string
	Name       string
	Request    string
	Response   string
	PbRequest  string
	PbResponse string
}

type portView struct {
	Name  string
	Snake string
	Field string
}

func buildPortViews(specs []layoutports.Spec) ([]portView, error) {
	views := make([]portView, 0, len(specs))
	seen := map[string]bool{}

	for _, spec := range specs {
		if !spec.NamesAForeignPort() {
			return nil, fmt.Errorf(
				"naming the controller ports: %q declares more than its name, grpc-rust-tonic writes no port of its own, so every entry names a port another cell provides",
				spec.Name,
			)
		}

		if !rustname.IsPascalIdent(spec.Name) {
			return nil, fmt.Errorf(
				"naming the controller ports: %q is not a Pascal case Rust ident, a port name starts with an upper case letter and holds letters and digits",
				spec.Name,
			)
		}

		if seen[spec.Name] {
			return nil, fmt.Errorf("naming the controller ports: %q is named twice, name a port once", spec.Name)
		}

		seen[spec.Name] = true

		views = append(views, portView{
			Name:  spec.Name,
			Snake: rustname.Snake(spec.Name),
			Field: rustname.Snake(spec.Name),
		})
	}

	return views, nil
}

type serviceView struct {
	Header           string
	Ports            []portView
	Package          string
	Cell             string
	CratePath        string
	ModulePrefix     string
	ServicePascal    string
	ServiceSnake     string
	ClientTrait      string
	ClientError      string
	ClientStruct     string
	ClientConfig     string
	ClientSetupError string
	ClientModule     string
	ClientName       string
	DriverStruct     string
	DriverConfig     string
	DriverError      string
	DriverService    string
	DriverModule     string
	DriverName       string
	DefaultAddress   string
	ControllerSnake  string
	ControllerTrait  string
	ControllerError  string
	PbClientMod      string
	PbServerMod      string
	Messages         []messageView
	Rpcs             []rpcView
	TraitTypes       []string
	AllTypes         []string
	Runtime          taxonomy.Member
	Taxonomy         []taxonomy.Member
	ManifestRpcs     []cellmanifest.Rpc
}

func manifestMessage(spec *Spec, name, module string) (cellmanifest.Message, error) {
	m, ok := messageByName(spec.Messages, name)
	if !ok {
		return cellmanifest.Message{}, fmt.Errorf("resolving message %q: not defined", name)
	}

	out := cellmanifest.Message{Type: rustname.Pascal(m.Name), Module: module}

	for _, f := range m.Fields {
		out.Fields = append(out.Fields, cellmanifest.Field{
			Name:     f.Name,
			Number:   f.Number,
			Kind:     string(f.Kind),
			Repeated: f.Repeated,
			Optional: f.Kind == FieldMessage && !f.Repeated,
			Scalar:   f.Scalar,
			Message:  f.Message,
		})
	}

	return out, nil
}

func manifestRpcs(spec *Spec, svc Service, module string) ([]cellmanifest.Rpc, error) {
	rpcs := make([]cellmanifest.Rpc, 0, len(svc.Rpcs))

	for _, r := range svc.Rpcs {
		request, err := manifestMessage(spec, r.Request, module)
		if err != nil {
			return nil, fmt.Errorf("building service %q: %w", svc.Name, err)
		}

		reply, err := manifestMessage(spec, r.Response, module)
		if err != nil {
			return nil, fmt.Errorf("building service %q: %w", svc.Name, err)
		}

		rpcs = append(rpcs, cellmanifest.Rpc{Name: r.Name, Request: request, Reply: reply})
	}

	return rpcs, nil
}

func ScalarRustType(kind string) string {
	switch kind {
	case "double":
		return "f64"
	case "float":
		return "f32"
	case "int32", "sint32", "sfixed32":
		return "i32"
	case "int64", "sint64", "sfixed64":
		return "i64"
	case "uint32", "fixed32":
		return "u32"
	case "uint64", "fixed64":
		return "u64"
	case "bool":
		return "bool"
	case "string":
		return "String"
	case "bytes":
		return "Vec<u8>"
	default:
		return "String"
	}
}

func buildMessageView(m Message) messageView {
	mv := messageView{Name: rustname.Pascal(m.Name), Binding: ignoredBinding}

	for _, f := range m.Fields {
		mv.Binding = messageBinding
		mv.Fields = append(mv.Fields, buildFieldView(f))
	}

	return mv
}

func buildFieldView(f Field) fieldView {
	ident := rustname.RustIdent(f.Name)
	moved := messageBinding + "." + ident

	if f.Kind == FieldScalar {
		t := ScalarRustType(f.Scalar)
		if f.Repeated {
			t = "Vec<" + t + ">"
		}

		return fieldView{Ident: ident, CoreType: t, PbType: t, ToCore: moved, ToPb: moved}
	}

	core := rustname.Pascal(f.Message)
	wrapper := "Option<"
	converted := moved + ".map(Into::into)"

	if f.Repeated {
		wrapper = "Vec<"
		converted = moved + ".into_iter().map(Into::into).collect()"
	}

	return fieldView{
		Ident:    ident,
		CoreType: wrapper + core + ">",
		PbType:   wrapper + "pb::" + core + ">",
		ToCore:   converted,
		ToPb:     converted,
	}
}

func Closure(spec *Spec, roots []string) ([]Message, error) {
	byName := map[string]Message{}
	for _, m := range spec.Messages {
		byName[m.Name] = m
	}

	seen := map[string]bool{}
	order := []string{}

	var visit func(name string) error
	visit = func(name string) error {
		if seen[name] {
			return nil
		}

		seen[name] = true

		m, ok := byName[name]
		if !ok {
			return fmt.Errorf("resolving message %q: not defined", name)
		}

		order = append(order, name)

		for _, f := range m.Fields {
			if f.Kind == FieldMessage {
				if err := visit(f.Message); err != nil {
					return err
				}
			}
		}

		return nil
	}

	for _, r := range roots {
		if err := visit(r); err != nil {
			return nil, err
		}
	}

	messages := make([]Message, 0, len(order))
	for _, name := range order {
		messages = append(messages, byName[name])
	}

	return messages, nil
}

func buildServiceView(spec *Spec, svc Service, opts Options, only bool) (serviceView, error) {
	roots := []string{}
	for _, r := range svc.Rpcs {
		roots = append(roots, r.Request, r.Response)
	}

	sort.Strings(roots)

	messages, err := Closure(spec, roots)
	if err != nil {
		return serviceView{}, fmt.Errorf("building service %q: %w", svc.Name, err)
	}

	ports, err := buildPortViews(opts.Ports)
	if err != nil {
		return serviceView{}, err
	}

	name := opts.Cell

	if !only {
		name = opts.Cell + "_" + rustname.Snake(svc.Name)
	}

	sv := serviceView{
		Header:           header,
		Ports:            ports,
		Package:          spec.Package,
		Cell:             opts.Cell,
		CratePath:        "crate::" + opts.Cell + "::",
		ModulePrefix:     opts.Cell + "::",
		ServicePascal:    rustname.Pascal(svc.Name),
		ServiceSnake:     rustname.Snake(svc.Name),
		ClientTrait:      rustname.Pascal(svc.Name) + "Client",
		ClientError:      rustname.Pascal(svc.Name) + "ClientError",
		ClientStruct:     rustname.Pascal(svc.Name) + "GrpcClient",
		ClientConfig:     rustname.Pascal(svc.Name) + "GrpcClientConfig",
		ClientSetupError: rustname.Pascal(svc.Name) + "GrpcClientError",
		ClientModule:     rustname.Snake(svc.Name) + "_grpc_client",
		ClientName:       name,
		DriverStruct:     rustname.Pascal(svc.Name) + "GrpcDriver",
		DriverConfig:     rustname.Pascal(svc.Name) + "GrpcDriverConfig",
		DriverError:      rustname.Pascal(svc.Name) + "GrpcDriverError",
		DriverService:    rustname.Pascal(svc.Name) + "GrpcService",
		DriverModule:     rustname.Snake(svc.Name) + "_grpc_driver",
		DriverName:       name,
		DefaultAddress:   DefaultAddress,
		ControllerSnake:  rustname.Snake(svc.Name),
		ControllerTrait:  rustname.Pascal(svc.Name) + "Controller",
		ControllerError:  rustname.Pascal(svc.Name) + "ControllerError",
		PbClientMod:      rustname.Snake(svc.Name) + "_client",
		PbServerMod:      rustname.Snake(svc.Name) + "_server",
		Runtime:          taxonomy.Runtime(rustname.Snake(svc.Name)),
		Taxonomy:         taxonomy.Detailed(rustname.Snake(svc.Name)),
	}

	for _, m := range messages {
		sv.Messages = append(sv.Messages, buildMessageView(m))
		sv.AllTypes = append(sv.AllTypes, rustname.Pascal(m.Name))
	}

	sv.ManifestRpcs, err = manifestRpcs(spec, svc, sv.ModulePrefix+"types::"+sv.ServiceSnake+"_messages")
	if err != nil {
		return serviceView{}, err
	}

	seenTrait := map[string]bool{}

	for _, r := range svc.Rpcs {
		sv.Rpcs = append(sv.Rpcs, rpcView{
			Ident:      rustname.Snake(r.Name),
			Name:       r.Name,
			Request:    rustname.Pascal(r.Request),
			Response:   rustname.Pascal(r.Response),
			PbRequest:  "pb::" + rustname.Pascal(r.Request),
			PbResponse: "pb::" + rustname.Pascal(r.Response),
		})

		for _, t := range []string{rustname.Pascal(r.Request), rustname.Pascal(r.Response)} {
			if !seenTrait[t] {
				seenTrait[t] = true

				sv.TraitTypes = append(sv.TraitTypes, t)
			}
		}
	}

	return sv, nil
}
