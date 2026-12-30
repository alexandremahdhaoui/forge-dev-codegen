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

package hexrust

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

var cratesOfObservability = []string{
	"opentelemetry", "opentelemetry-proto", "opentelemetry_sdk", "prost", "reqwest", "serde", "serde_json", "thiserror",
}

func (w *writer) traces() bool {
	return slices.ContainsFunc(slices.Collect(maps.Values(w.merged.Drivers)), func(d cellmanifest.DriverEntry) bool { return d.Driver.Traces() })
}

func (w *writer) addLogs() error {
	content, err := observability.RustLogs(header, w.hasRequestIDs(), w.traces())
	if err != nil {
		return err
	}

	return w.add(rustlayers.Types, wire.ModuleOfLogs, content)
}

func (w *writer) addObservability() error {
	if !w.traces() {
		return nil
	}

	if err := portkinds.CheckCratesOf(w.srcDir, "the port Observability of a server", cratesOfObservability); err != nil {
		return err
	}

	files, err := observability.Rust(header)
	if err != nil {
		return err
	}

	for _, place := range sortedKeys(files) {
		if err := w.write(path.Base(path.Dir(place)), entryOfObservability(place), files[place]); err != nil {
			return err
		}
	}

	port, adapters := observability.Provides()
	w.adapt(adapters...)

	return w.provide(port)
}

func entryOfObservability(place string) modEntry {
	module := strings.TrimSuffix(path.Base(place), ".rs")
	alias := strings.TrimPrefix(module, generatedPrefix+"_")

	if path.Base(path.Dir(place)) != rustlayers.Controller {
		return modEntry{Module: module, Alias: alias}
	}

	if alias == rustname.Snake(observability.Controller) {
		return modEntry{Module: module, Exports: []string{observability.Controller}}
	}

	return modEntry{
		Module: module, Exports: []string{observability.Controller + "Impl", observability.Controller + "Ports"}, Implementation: true,
	}
}

func hiddenSecretsOfObservability() controllerView {
	v := controllerView{Name: strings.TrimSuffix(observability.Controller, "Controller")}

	for method, request := range map[string]string{
		"begin": "ActiveRequest", "end": "ActiveRequest", "record": "Request", "record_call": "Call",
		"record_message": "Message", "count_sessions": "SessionsChanged",
	} {
		v.Methods = append(v.Methods, methodView{
			Ident: method, Passes: "request",
			Signature: fmt.Sprintf("fn %s(&self, request: &crate::types::observability::%s) -> Result<(), ControllerError>", method, request),
		})
	}

	slices.SortFunc(v.Methods, func(a, b methodView) int { return strings.Compare(a.Ident, b.Ident) })

	return v
}
