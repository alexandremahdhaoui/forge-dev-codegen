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

package program

import (
	"maps"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

func DomainsWithEvents(spec controllers.Spec, merged cellmanifest.Merged) []string {
	queue, records := []string{}, false

	portsOf := func(call string) []string {
		called, _, _ := spec.Call(call)

		return called.Ports
	}

	for _, entry := range merged.Drivers {
		if entry.Driver.Command != "" {
			continue
		}

		records = records || entry.Driver.Traces()

		for _, call := range entry.Driver.Calls {
			queue = append(queue, portsOf(call)...)
		}
	}

	if !records {
		return nil
	}

	seen, domains := map[string]bool{}, map[string]bool{}

	for len(queue) > 0 {
		port := queue[0]
		queue = queue[1:]

		if seen[port] {
			continue
		}

		seen[port] = true

		if store, isAStore := spec.Store(port); isAStore && slices.Contains(store.Adapters, controllers.AdapterSqlite) {
			domains[store.Domain] = true
		}

		for _, parallel := range spec.ParallelPorts {
			if parallel.Name == port {
				queue = append(queue, portsOf(parallel.Calls)...)
			}
		}

		for _, entry := range merged.Adapters {
			if entry.Adapter.Implements == port {
				queue = append(queue, entry.Adapter.Ports...)
			}
		}
	}

	return slices.Sorted(maps.Keys(domains))
}
