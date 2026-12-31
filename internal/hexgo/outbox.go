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
	"maps"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/outbox"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
)

func (w *writer) domainsWithEvents() []string { return program.DomainsWithEvents(w.spec, w.merged()) }

func (w *writer) addOutbox() error {
	if len(w.domainsWithEvents()) == 0 {
		return nil
	}

	files, err := outbox.Go(header, w.module)
	if err != nil {
		return err
	}

	for _, place := range slices.Sorted(maps.Keys(files)) {
		if err := w.add(place, []byte(files[place])); err != nil {
			return err
		}
	}

	return nil
}
