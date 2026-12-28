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
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

var (
	librariesOfObservability = []string{
		"go.opentelemetry.io/otel", "go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp",
		"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp", "go.opentelemetry.io/otel/metric",
		"go.opentelemetry.io/otel/sdk", "go.opentelemetry.io/otel/sdk/metric", "go.opentelemetry.io/otel/trace",
	}

	controllerOfObservability = controllers.Controller{Name: observability.Port, Ports: []string{observability.Port}}
)

func (w *writer) traces() bool {
	return slices.ContainsFunc(w.drivers, func(d cellmanifest.Driver) bool { return d.Traces })
}

func (w *writer) addObservability(version string) error {
	if !w.traces() {
		return nil
	}

	if version == "" {
		return errors.New("the forge-dev.yaml of the program has no version, and a server sends its version with each metric. Add a line such as version: 0.1.0")
	}

	if err := gomodule.CheckLibraries(w.srcDir, "the port Observability of a server", librariesOfObservability...); err != nil {
		return err
	}

	files, err := observability.Go(header, w.module)
	if err != nil {
		return err
	}

	for _, place := range slices.Sorted(maps.Keys(files)) {
		if err := w.add(place, []byte(files[place])); err != nil {
			return err
		}
	}

	port, adapters := observability.Provides()
	w.ports = append(w.ports, port)

	for _, adapter := range adapters {
		adapter.Type, adapter.Settings = strings.TrimPrefix(adapter.Type, observability.Port), nil
		w.provide(adapterPackage(observability.Port), adapter)

		built := w.built[adapter.Name]
		built.Constants = []assignment{{Name: "Service", Value: configgen.Quote(w.binary)}, {Name: "Version", Value: configgen.Quote(version)}}
		w.built[adapter.Name] = built
	}

	return nil
}
