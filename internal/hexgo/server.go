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
	"maps"
	"math"
	"path"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const healthPlace = "internal/driver/healthdriver"

type mainServer struct {
	Name          string
	About         string
	Loader        string
	Flags         []program.Flag
	Secrets       []string
	Ports         []mainPort
	Controllers   []mainController
	Drivers       []mainDriver
	HealthSources string
	Injection     *mainInjection
}

type mainDriver struct {
	Name        string
	Var         string
	Package     string
	Enabled     string
	Addr        string
	Settings    string
	Controllers []string
	IsWrapped   bool

	OpenRequests *limitOfOpen
}

type limitOfOpen struct {
	Field   string
	Key     string
	Largest int64
}

func limitNamed(key string) *limitOfOpen {
	return &limitOfOpen{Field: goname.Exported(key), Key: key, Largest: math.MaxUint32}
}

type building struct {
	Ports     []mainPort
	Before    string
	After     string
	Injection *mainInjection
}

func (c mainCommand) Building() building {
	return building{Ports: c.Ports, Before: "nil, input, screen.Explain(", After: ")", Injection: c.Injection}
}

func (b building) Databases() []databaseView {
	needed := []databaseView{}

	for _, kind := range slices.Sorted(maps.Keys(databases)) {
		if slices.ContainsFunc(b.Ports, func(p mainPort) bool {
			return slices.ContainsFunc(p.Adapters, func(a mainAdapter) bool { return slices.Contains(a.Needs, databases[kind].Var) })
		}) {
			needed = append(needed, databases[kind])
		}
	}

	return needed
}

func (s mainServer) Building() building { return building{Ports: s.Ports, Injection: s.Injection} }

func (s mainServer) DriverNames() string {
	names := make([]string, 0, len(s.Drivers))
	for _, driver := range s.Drivers {
		names = append(names, driver.Name)
	}

	return strings.Join(names, ", ")
}

func (s mainServer) readsAPath() bool {
	return slices.ContainsFunc(s.Ports, mainPort.readsAPath) || slices.ContainsFunc(s.Controllers, mainController.readsAPath)
}

func (w *writer) addHealthChecks() error {
	if len(w.drivers) == 0 {
		return nil
	}

	if err := w.addJSONValues(); err != nil {
		return err
	}

	return w.render(path.Join(healthPlace, filePrefix+"health.go"), "health.go.tmpl", map[string]string{"Header": header, "Texts": w.packageOf("internal/util/texts")})
}

func (w *writer) serverOf(p program.Plan, tool cellmanifest.Tool, imports map[string]bool) (*mainServer, error) {
	server := p.Server()
	keys := server.Loader.Fields()

	if err := refuseListsOfObjects(keys); err != nil {
		return nil, err
	}

	s := &mainServer{Name: program.ServeCommand, About: server.About, Flags: server.Flags, HealthSources: p.HealthSources(), Secrets: secretsOf(keys)}

	s.Loader = "Load" + goname.Exported(w.binary) + "Config"
	if tool.Name != "" {
		s.Loader = "Load" + goname.Exported(w.binary) + goname.Exported(program.ServeCommand) + "Config"
	}

	s.Injection = w.injectionOf(keys, false, imports)

	for _, port := range p.Ports {
		s.Ports = append(s.Ports, w.mainPortOf(port, imports))
	}

	called := []string{}

	for i, driver := range p.Drivers {
		place := strings.TrimPrefix(driver.Module, "driver::")
		imports[w.packageOf("internal/driver/"+place)] = true

		s.Drivers = append(s.Drivers, mainDriver{
			Name: driver.Name, Var: goname.Unexported(driver.Name) + "Driver", Package: place, Enabled: goname.Exported(driver.EnabledKey),
			Addr: goname.Exported(program.ConfigKey(driver.Name, program.AddressField)), Settings: strings.Join(driver.Settings, ", "),
			IsWrapped: driver.Wraps && s.Injection != nil,
		})

		if s.Drivers[i].IsWrapped {
			imports[w.packageOf(injectionDriver)] = true
		}

		if driver.AnswersRequests() {
			key := program.ConfigKey(driver.Name, cellmanifest.OpenRequestsField)
			s.Drivers[i].OpenRequests = limitNamed(key)
		}

		for _, trait := range driver.Controllers {
			name := strings.TrimSuffix(trait, "Controller")
			s.Drivers[i].Controllers = append(s.Drivers[i].Controllers, controllerVar(name))
			called = append(called, name)
		}
	}

	login := controllers.Controller{Name: controllers.Authentication, Ports: []string{crateports.TicketVerifierPort}}

	isBuiltAlready := func(name string) bool {
		return slices.ContainsFunc(p.Controllers, func(c program.Controller) bool { return c.Name == name && c.IsBuiltByAPort })
	}

	for _, declared := range append([]controllers.Controller{login}, w.spec.Controllers...) {
		if slices.Contains(called, declared.Name) && !isBuiltAlready(declared.Name) {
			c := w.mainControllerOf(declared, tool, imports)
			w.importRunsOf(c, imports)
			s.Controllers = append(s.Controllers, c)
		}
	}

	imports[w.packageOf(healthPlace)], imports[w.packageOf("internal/util/texts")] = true, true

	return s, nil
}
