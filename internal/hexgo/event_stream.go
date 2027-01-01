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
	"path"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	eventStreamPlace = "internal/util/eventstream"
	typeOfEvents     = "eventstream.Events["
)

func eventsOf(event string) string { return typeOfEvents + event + "]" }

func (w *writer) hasAStream() bool {
	ofAController := slices.ContainsFunc(w.spec.Controllers, func(c controllers.Controller) bool {
		return slices.ContainsFunc(c.Methods, func(m controllers.Method) bool { return m.Stream != "" })
	})
	ofAPort := slices.ContainsFunc(w.ports, func(p cellmanifest.Port) bool {
		return slices.ContainsFunc(p.Rpcs, func(rpc cellmanifest.Rpc) bool { return rpc.Stream })
	})
	ofAStore := slices.ContainsFunc(w.spec.Stores, func(s controllers.Store) bool { return s.Publishes != nil })

	return ofAController || ofAPort || ofAStore
}

func (w *writer) addEventStream() error {
	if !w.hasAStream() {
		return nil
	}

	return w.render(path.Join(eventStreamPlace, filePrefix+"eventstream.go"), "event_stream.go.tmpl", map[string]string{"Header": header})
}
