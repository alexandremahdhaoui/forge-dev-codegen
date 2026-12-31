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

package observability

import (
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	Port       = "Observability"
	Controller = "ObservabilityController"

	Collector = "observability_collector"
	Directory = "observability_directory"

	placeWithoutASetting = "observability"
)

func Provides() (cellmanifest.Port, []cellmanifest.Adapter) {
	program := map[string]string{"service": `env!("CARGO_BIN_NAME").to_string()`, "version": `env!("CARGO_PKG_VERSION").to_string()`}

	return cellmanifest.Port{Trait: Port, Module: "port::observability"}, []cellmanifest.Adapter{
		{
			Name: Collector, Type: "ObservabilityCollector", Module: "adapter::observability_collector",
			Implements: Port, Fallible: true, Settings: program, Operations: cellmanifest.OperationsThatRunOnce("measure", "sendEvents", "trace"),
			Config: map[string]cellmanifest.ConfigField{
				"url": {
					Type: cellmanifest.FieldTypeString, Required: true,
					Description: "The url of the OpenTelemetry collector that receives metrics, traces and events, such as http://collector:4318",
				},
				cellmanifest.TimeLimitField: cellmanifest.TimeLimit(Collector),
			},
		},
		{
			Name: Directory, Type: "ObservabilityDirectory", Module: "adapter::observability_directory",
			Implements: Port, Fallible: true, Settings: program,
			Config: map[string]cellmanifest.ConfigField{
				"path": {
					Type: cellmanifest.FieldTypeString, Format: cellmanifest.FormatDirectory, Default: placeWithoutASetting,
					Description: "The directory that receives the files metrics.jsonl, traces.jsonl and events.jsonl, which grow with each request",
				},
			},
		},
	}
}
