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

package vectorsrust

import (
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/grpcrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/taxonomy"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/udprust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	kindRest = "rest"
	kindGrpc = "grpc"
	kindUdp  = "udp"

	prefixOfAnRpc     = "grpc_"
	prefixOfADatagram = "udp_"
	cellConfigFile    = "forge-dev.yaml"
	filler            = "a vector"
)

type cellConfig struct {
	Kind    string         `json:"kind"`
	OpenAPI specPath       `json:"openapi"`
	Proto   specPath       `json:"proto"`
	Layout  map[string]any `json:"layout"`
}

type specPath struct {
	SpecPath string `json:"specPath"`
}

type driver struct {
	kind       string
	cell       string
	calls      map[string]wire.BoundCall
	traits     []string
	messages   map[string]wire.Message
	document   *restapi.Spec
	operations map[string]restapi.Operation
	service    *grpcrust.Service
	protocol   string
	rpcs       map[string]grpcrust.Rpc
	hello      string
	goodbye    string
	source     string
}

type program struct {
	crate   string
	spec    controllers.Spec
	drivers []driver
}

type mockView struct {
	Trait   string
	Methods []string
}

func readProgram(root, service string) (program, error) {
	crate := rustname.Snake(service)
	if !rustname.IsModuleName(crate) {
		return program{}, refusal.In(refusal.Config, fmt.Errorf("the name %q gives no crate of Rust", service), "name")
	}

	spec, err := controllers.Read(root)
	if err != nil {
		return program{}, err
	}

	p := program{crate: crate, spec: spec}

	cells, err := filepath.Glob(filepath.Join(root, goldenpath.DriverDirectory, "*", cellConfigFile))
	if err != nil {
		return program{}, fmt.Errorf("finding the drivers: %w", err)
	}

	for _, file := range cells {
		d, serves, err := p.readDriver(filepath.Dir(file))
		if err != nil {
			return program{}, refusal.InAnotherFile(fmt.Errorf("reading %s/%s: %w", goldenpath.DriverDirectory, filepath.Base(filepath.Dir(file)), err))
		}

		if serves {
			p.drivers = append(p.drivers, d)
		}
	}

	if len(p.drivers) == 0 {
		return program{}, fmt.Errorf("%s holds no cell of the kind %s, %s or %s, so no vector can run", goldenpath.DriverDirectory, kindRest, kindGrpc, kindUdp)
	}

	return p, nil
}

func (p program) readDriver(directory string) (driver, bool, error) {
	source, err := os.ReadFile(filepath.Join(directory, cellConfigFile))
	if err != nil {
		return driver{}, false, err
	}

	var config cellConfig
	if err := yaml.Unmarshal(source, &config); err != nil {
		return driver{}, false, fmt.Errorf("parsing %s: %w", cellConfigFile, err)
	}

	d, layout := driver{kind: config.Kind, cell: filepath.Base(directory)}, wire.Layout{}

	switch config.Kind {
	case kindRest:
		err = d.readOperations(filepath.Join(directory, config.OpenAPI.SpecPath))
	case kindGrpc:
		err = d.readRpcs(filepath.Join(directory, config.Proto.SpecPath), grpcrust.Parse)
	case kindUdp:
		err = d.readRpcs(filepath.Join(directory, config.Proto.SpecPath), d.parseDatagrams)
	default:
		return driver{}, false, nil
	}

	if err != nil {
		return driver{}, false, err
	}

	if config.Kind == kindUdp {
		var sessions udprust.Sessions

		sessions, layout, err = udprust.ReadLayout(config.Layout, directory)
		d.hello, d.goodbye = sessions.Hello, sessions.Goodbye
	} else {
		layout, err = wire.ReadLayout(config.Layout, directory)
	}

	if err != nil {
		return driver{}, false, err
	}

	calls, called, err := wire.Bind(layout.Calls, "operation", d.surface(), p.spec)
	if err != nil {
		return driver{}, false, err
	}

	d.calls = calls
	d.traits, err = p.spec.Traits(called)

	return d, true, err
}

func (d *driver) readOperations(file string) error {
	source, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("reading the API document: %w", err)
	}

	if d.document, err = restapi.Parse(source); err != nil {
		return err
	}

	d.messages, d.operations = d.document.Messages(), map[string]restapi.Operation{}
	for _, op := range d.document.Operations {
		d.operations[op.ID] = op
	}

	return nil
}

func (d *driver) parseDatagrams(document []byte) (*grpcrust.Spec, error) {
	spec, err := udprust.Parse(document)
	if err != nil {
		return nil, err
	}

	d.source, err = udprust.WireOf(spec)

	return spec, err
}

func (d *driver) readRpcs(file string, parse func([]byte) (*grpcrust.Spec, error)) error {
	source, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("reading the proto document: %w", err)
	}

	spec, err := parse(source)
	if err != nil {
		return err
	}

	if len(spec.Services) != 1 {
		return fmt.Errorf("the proto document declares %d services, one cell holds one service", len(spec.Services))
	}

	d.service, d.protocol, d.rpcs = &spec.Services[0], spec.Package, map[string]grpcrust.Rpc{}
	d.messages = grpcrust.MessagesIn(d.module(), spec)

	for _, rpc := range d.service.Rpcs {
		d.rpcs[rpc.Name] = rpc
	}

	return nil
}

func (d driver) module() string { return "support::" + d.cell + "_messages" }

func (d driver) surface() []string {
	if d.kind == kindRest {
		return slices.Sorted(maps.Keys(d.operations))
	}

	return slices.Sorted(maps.Keys(d.rpcs))
}

func (d driver) operationOf(name string) string {
	switch d.kind {
	case kindGrpc:
		return prefixOfAnRpc + name
	case kindUdp:
		return prefixOfADatagram + rustname.Snake(name)
	default:
		return name
	}
}

func (d driver) rpcOf(operation string) grpcrust.Rpc {
	for name, rpc := range d.rpcs {
		if d.operationOf(name) == operation {
			return rpc
		}
	}

	return grpcrust.Rpc{}
}

func (d driver) vectorNames() []string {
	names := d.surface()
	for i := range names {
		names[i] = d.operationOf(names[i])
	}

	return names
}

func (p program) driverOf(operation string) (driver, error) {
	found, names := []driver{}, []string{}

	for _, d := range p.drivers {
		names = append(names, d.vectorNames()...)
		if slices.Contains(d.vectorNames(), operation) {
			found = append(found, d)
		}
	}

	switch len(found) {
	case 0:
		slices.Sort(names)

		return driver{}, fmt.Errorf("no driver serves %s, the operations are %s", operation, strings.Join(slices.Compact(names), ", "))
	case 1:
		return found[0], nil
	default:
		return driver{}, fmt.Errorf("%s stands in %s and in %s, one vector tests one driver", operation,
			path.Join(goldenpath.DriverDirectory, found[0].cell), path.Join(goldenpath.DriverDirectory, found[1].cell))
	}
}

func (p program) testOf(v vector) (driver, testView, error) {
	d, err := p.driverOf(v.Operation)
	if err != nil {
		return d, testView{}, refusal.At(err, "operation")
	}

	test := testView{Name: v.Case, Kind: d.kind, Driver: p.crate + "::driver::" + d.cell}

	switch d.kind {
	case kindGrpc:
		test, err = p.callOf(test, d, v)
	case kindUdp:
		test, err = p.datagramOf(test, d, v)
	default:
		test, err = p.requestOf(test, d, v)
	}

	return d, test, err
}

func (p program) controllersOf(d driver, login string, expected ...expectation) []controllerView {
	views := make([]controllerView, 0, len(d.traits))

	for _, trait := range d.traits {
		v := controllerView{Trait: trait, Ident: rustname.Snake(trait)}
		if trait == controllers.AuthenticationTrait {
			v.Login = login
		}

		for _, e := range expected {
			if e.Trait == trait {
				v.Expected = append(v.Expected, e)
			}
		}

		views = append(views, v)
	}

	return views
}

func (p program) mocksOf(traits []string) []mockView {
	mocks := []mockView{}

	for _, c := range p.spec.Controllers {
		if !slices.Contains(traits, c.Name+"Controller") {
			continue
		}

		mock := mockView{Trait: c.Name + "Controller"}
		for _, m := range c.Methods {
			mock.Methods = append(mock.Methods, p.signatureOf(c, m))
		}

		mocks = append(mocks, mock)
	}

	return mocks
}

func (p program) signatureOf(c controllers.Controller, m controllers.Method) string {
	arguments, answer := "&self", "()"

	if m.Subject {
		arguments += ", subject: " + p.typePath(controllers.SubjectType)
	}

	if m.Input != "" {
		arguments += ", input: " + p.typePath(m.Input)
	}

	if m.Changes {
		arguments += ", changes: &mut " + p.crate + "::types::" + c.Snake + "_ports::" + c.Name + "Changes"
	}

	if m.Answer != nil {
		answer = m.Answer.Rust(p.typePath)
	}

	if m.Stream != "" {
		answer = p.crate + "::" + wire.PathOfEvents + "<" + p.typePath(m.Stream) + ">"
	}

	return "fn " + m.Ident + "(" + arguments + ") -> Result<" + answer + ", " + p.crate + "::controller::ControllerError>;"
}

func (p program) typePath(name string) string {
	return p.crate + "::types::" + rustname.Snake(name) + "::" + name
}

func (p program) calledWith(call wire.BoundCall, subject, input string) expectation {
	e := expectationOf(call)
	names := []string{}

	if call.Method.Subject {
		names = append(names, "subject")
		e.Checks = append(e.Checks, "assert_eq!(subject.id, "+configgen.Quote(subject)+");")
	}

	if call.Method.Input != "" {
		names = append(names, "input")
		e.Checks = append(e.Checks, "assert_eq!(input, "+input+");")
	}

	e.Arguments = strings.Join(names, ", ")

	return e
}

func (p program) refusalOf(kind taxonomy.Member, text string) (string, error) {
	messages := []string{}

	for _, value := range []string{filler, text} {
		for _, declared := range p.spec.Errors {
			if declared.Kind.Variant != kind.Variant {
				continue
			}

			messages = append(messages, fmt.Sprintf("%q", declared.Message))

			if !strings.Contains(declared.With(value), text) || strings.Trim(configgen.Quote(value), `"`) != value {
				continue
			}

			function := declared.RustFunction()
			arguments := slices.Repeat([]string{configgen.Quote(value)}, len(function.Arguments))

			return "Err(" + p.crate + "::controller::ControllerError::" + function.Function + "(" + strings.Join(arguments, ", ") + "))", nil
		}
	}

	name := strings.ToLower(kind.Variant[:1]) + kind.Variant[1:]
	if len(messages) == 0 {
		return "", refusal.At(fmt.Errorf("%s has no error of the kind %s, so no controller can answer it", controllers.File, name), "expectedError")
	}

	return "", refusal.At(fmt.Errorf("%s has no error of the kind %s whose message can hold %q, its messages are %s",
		controllers.File, name, text, strings.Join(messages[:len(messages)/2], ", ")), "expectedErrorSubstring")
}

func kindNamed(name string) (taxonomy.Member, error) {
	if member, known := taxonomy.ByVariant(name); known && slices.Contains(taxonomy.DetailedVariantNames(), name) {
		return member, nil
	}

	return taxonomy.Member{}, refusal.At(fmt.Errorf("expectedError %q is no kind of an error, the kinds are %s", name, strings.Join(taxonomy.DetailedVariantNames(), ", ")), "expectedError")
}
