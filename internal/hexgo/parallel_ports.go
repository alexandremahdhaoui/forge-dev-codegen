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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type parallelPort struct {
	Header  string
	Package string
	Port    string
	Types   string
	Logs    string
	Calls   string
	Input   string
	Answer  string
	Adapter string
}

func (p parallelPort) Called() string {
	answer := "error"
	if p.Answer != "" {
		answer = "(" + p.Answer + ", error)"
	}

	return "func(ctx context.Context, input " + p.Input + ") " + answer
}

func (w *writer) addParallelPorts() error {
	for _, declared := range w.spec.ParallelPorts {
		if declared.Name == reservedPort {
			return fmt.Errorf("%s port %q: %w", controllers.ParallelKind, declared.Name, errReservedPort)
		}

		port := parallelPort{
			Header: header, Package: adapterPackage(declared.Name), Port: declared.Name, Types: w.packageOf(w.typesPlace()), Logs: w.packageOf(logsPlace),
			Calls: declared.Calls, Input: w.typesPackage() + "." + declared.Input, Adapter: goname.Exported(controllers.ParallelAdapter),
		}
		if declared.Answer != nil {
			port.Answer = w.goType(*declared.Answer)
		}

		for file, template := range map[string]string{"port": "parallel_port", controllers.ParallelAdapter: "parallel_threads"} {
			if err := w.render(path.Join(adapterPlace(declared.Name), filePrefix+file+".go"), template+".go.tmpl", port); err != nil {
				return err
			}
		}

		name := rustname.AdapterName(declared.Name, controllers.ParallelAdapter)
		config := map[string]cellmanifest.ConfigField{cellmanifest.MaxConcurrentCallsField: cellmanifest.MaxConcurrentCalls(declared.Calls)}

		w.ports = append(w.ports, cellmanifest.Port{Trait: declared.Name, Module: "port"})
		w.adapters = append(w.adapters, cellmanifest.Adapter{
			Name: name, Type: port.Adapter, Module: "adapter", Implements: declared.Name, Config: config, Fallible: true, Calls: declared.Calls,
		})
		w.built[name] = builtAdapter{
			Package: port.Package, New: port.Adapter, Config: config, Fields: map[string]string{cellmanifest.MaxConcurrentCallsField: goname.Exported(cellmanifest.MaxConcurrentCallsKey)},
		}
	}

	return nil
}
