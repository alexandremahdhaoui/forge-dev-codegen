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

	collector = "observability_collector"
	directory = "observability_directory"
)

const (
	urlWithoutASetting       = ""
	directoryWithoutASetting = ""
	AdapterOfAChart          = ""
)

func Provides() (cellmanifest.Port, []cellmanifest.Adapter) {
	program := map[string]string{"service": `env!("CARGO_BIN_NAME").to_string()`, "version": `env!("CARGO_PKG_VERSION").to_string()`}

	return cellmanifest.Port{Trait: Port, Module: "port::observability"}, []cellmanifest.Adapter{
		{
			Name: collector, Type: "ObservabilityCollector", Module: "adapter::observability_collector",
			Implements: Port, Fallible: true, Settings: program,
			Config: map[string]cellmanifest.ConfigField{
				"url": requiredUnless(urlWithoutASetting, cellmanifest.ConfigField{
					Type:        cellmanifest.FieldTypeString,
					Description: "The url of the OpenTelemetry collector that receives metrics and traces, such as http://collector:4318",
				}),
				cellmanifest.TimeLimitField: cellmanifest.TimeLimit(collector),
			},
		},
		{
			Name: directory, Type: "ObservabilityDirectory", Module: "adapter::observability_directory",
			Implements: Port, Fallible: true, Settings: program,
			Config: map[string]cellmanifest.ConfigField{
				"path": requiredUnless(directoryWithoutASetting, cellmanifest.ConfigField{
					Type: cellmanifest.FieldTypeString, Format: cellmanifest.FormatDirectory,
					Description: "The directory that receives the files metrics.jsonl and traces.jsonl",
				}),
			},
		},
	}
}

func requiredUnless(withoutASetting string, field cellmanifest.ConfigField) cellmanifest.ConfigField {
	if withoutASetting == "" {
		field.Required = true
	} else {
		field.Default = withoutASetting
	}

	return field
}
