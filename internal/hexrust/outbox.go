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
	"path"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/outbox"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
)

const outboxDriver = "outbox"

func (w *writer) domainsWithEvents() []string { return program.DomainsWithEvents(w.spec, w.merged) }

func (w *writer) addOutbox() error {
	if len(w.domainsWithEvents()) == 0 {
		return nil
	}

	files, err := outbox.Rust(header)
	if err != nil {
		return err
	}

	for _, place := range sortedKeys(files) {
		layer := path.Base(path.Dir(place))
		if layer == outboxDriver {
			w.addDriver(outboxDriver, files[place])

			continue
		}

		if err := w.write(layer, entryOfOutbox(layer, place), files[place]); err != nil {
			return err
		}
	}

	return nil
}

func entryOfOutbox(layer, place string) modEntry {
	module := strings.TrimSuffix(path.Base(place), ".rs")

	switch {
	case layer != rustlayers.Controller:
		return modEntry{Module: module, Alias: strings.TrimPrefix(module, generatedPrefix+"_")}
	case strings.HasSuffix(module, "_impl"):
		return modEntry{Module: module, Exports: []string{"OutboxControllerImpl", "OutboxControllerPorts"}, Implementation: true}
	default:
		return modEntry{Module: module, Exports: []string{"OutboxController"}}
	}
}
