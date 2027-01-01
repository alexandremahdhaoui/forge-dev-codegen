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
	_ "embed"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
)

//go:embed files/event_stream.rs
var eventStream string

func (w *writer) addEvents() error {
	if w.hasEvents {
		return nil
	}

	w.hasEvents = true

	return w.add(rustlayers.Types, wire.ModuleOfEvents, header+"\n\n"+eventStream)
}

func hasAStream(c controllers.Controller) bool {
	return slices.ContainsFunc(c.Methods, func(m controllers.Method) bool { return m.Stream != "" })
}
