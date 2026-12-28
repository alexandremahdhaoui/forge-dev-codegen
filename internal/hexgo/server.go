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
	"math"
	"path"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const healthPlace = "internal/driver/healthdriver"

type mainServer struct {
	Name          string
	About         string
	Loader        string
	Flags         []hexrust.ProgramFlag
	Secrets       []string
	Ports         []mainPort
	Controllers   []mainController
	Drivers       []mainDriver
	HealthSources string
	Traces        bool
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

	OpenRequests *limitOfRequests
}

type limitOfRequests struct {
	Field   string
	Key     string
	Largest int64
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

func (w *writer) addRequestIDs() error {
	hasClient := slices.ContainsFunc(w.ports, func(p cellmanifest.Port) bool { return len(p.Rpcs) > 0 })
	if !w.traces() && !hasClient {
		return nil
	}

	names := map[string]string{"Header": header, "TraceHeader": wire.TraceHeader, "RequestIDHeader": wire.RequestIDHeader}

	return w.render(path.Join("internal/util/requestids", filePrefix+"request_ids.go"), "request_ids.go.tmpl", names)
}

func (w *writer) controllersOf(driver cellmanifest.Driver) ([]string, error) {
	names, err := w.spec.Traits(driver.Calls)
	if err != nil {
		return nil, fmt.Errorf("driver %q: %w", driver.Name, err)
	}

	for i := range names {
		names[i] = strings.TrimSuffix(names[i], "Controller")
	}

	return names, nil
}

func (w *writer) serverOf(planned hexrust.ProgramServer, tool cellmanifest.Tool, imports map[string]bool) (*mainServer, error) {
	if err := refuseListsOfObjects(planned.Keys); err != nil {
		return nil, err
	}

	s := &mainServer{Name: program.ServeCommand, About: planned.About, Flags: planned.Flags, HealthSources: planned.HealthSources, Secrets: secretsOf(planned.Keys), Traces: w.traces()}

	s.Loader = "Load" + goname.Exported(w.binary) + "Config"
	if tool.Name != "" {
		s.Loader = "Load" + goname.Exported(w.binary) + goname.Exported(program.ServeCommand) + "Config"
	}

	s.Injection = w.injectionOf(planned.Keys, false, imports)

	for _, port := range planned.Ports {
		s.Ports = append(s.Ports, w.mainPortOf(port, imports))
	}

	called := []string{}

	for i, wired := range planned.Drivers {
		driver := w.drivers[slices.IndexFunc(w.drivers, func(d cellmanifest.Driver) bool { return d.Name == wired.Name })]
		place := strings.TrimPrefix(driver.Module, "driver::")
		imports[w.packageOf("internal/driver/"+place)] = true

		s.Drivers = append(s.Drivers, mainDriver{
			Name: driver.Name, Var: goname.Unexported(driver.Name) + "Driver", Package: place, Enabled: goname.Exported(wired.EnabledKey),
			Addr: goname.Exported(program.ConfigKey(driver.Name, "addr")), Settings: strings.Join(wired.Settings, ", "),
			IsWrapped: driver.Wraps && s.Injection != nil,
		})

		if s.Drivers[i].IsWrapped {
			imports[w.packageOf(injectionDriver)] = true
		}

		if _, isLimited := driver.Config[cellmanifest.OpenRequestsField]; isLimited {
			key := program.ConfigKey(driver.Name, cellmanifest.OpenRequestsField)
			s.Drivers[i].OpenRequests = &limitOfRequests{Field: goname.Exported(key), Key: key, Largest: math.MaxUint32}
		}

		names, err := w.controllersOf(driver)
		if err != nil {
			return nil, err
		}

		if driver.Traces {
			names = append(names, observability.Port)
		}

		for _, name := range names {
			s.Drivers[i].Controllers = append(s.Drivers[i].Controllers, controllerVar(name))
			called = append(called, name)
		}
	}

	login := controllers.Controller{Name: controllers.Authentication, Ports: []string{crateports.TicketVerifierPort}}

	for _, declared := range append([]controllers.Controller{login, controllerOfObservability}, w.spec.Controllers...) {
		if slices.Contains(called, declared.Name) {
			c := w.mainControllerOf(declared, tool, imports)
			w.importRunsOf(c, imports)
			s.Controllers = append(s.Controllers, c)
		}
	}

	imports[w.packageOf(healthPlace)], imports[w.packageOf("internal/util/texts")] = true, true

	return s, nil
}
