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

package restgo_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func withoutEachPart(part any, place string, visit func(removed string)) {
	fields, _ := part.(map[string]any)

	for _, name := range slices.Sorted(maps.Keys(fields)) {
		value := fields[name]
		delete(fields, name)
		visit(place + " " + name)

		fields[name] = value
		withoutEachPart(value, place+" "+name, visit)
	}

	entries, _ := part.([]any)
	for i, entry := range entries {
		withoutEachPart(entry, fmt.Sprintf("%s %d", place, i), visit)
	}
}

func TestADocumentWithoutOneOfItsPartsIsRefusedLikeInRust(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		document, inGo, inRust string
		parts                  int
	}{
		"the server of the notes":   {"api/notes.v1.yaml", "internal/driver/restdriver", "driver/rest", 100},
		"the client of the notes":   {"api/notes.v1.yaml", "internal/adapter/notesclientadapter", "adapter/notes_client", 100},
		"the server of the players": {"api/players.v1.yaml", "internal/driver/playersdriver", "driver/players", 100},
		"the client of the places":  {"api/places.v1.yaml", "internal/adapter/placesclientadapter", "adapter/places_client", 30},
	} {
		document := test.document

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			inGo, inRust := goprogramtest.Copy(t, "testdata/go"), goprogramtest.Copy(t, "testdata/rust")
			goprogramtest.DeclarePlayers(t, inGo)
			goprogramtest.DeclarePlayers(t, inRust)

			var whole any
			if err := yaml.Unmarshal([]byte(goprogramtest.Read(t, inGo, document)), &whole); err != nil {
				t.Fatal(err)
			}

			removed := 0

			withoutEachPart(whole, document, func(place string) {
				removed++

				changed, err := yaml.Marshal(whole)
				if err != nil {
					t.Fatal(err)
				}

				goprogramtest.Write(t, inGo, document, string(changed))
				goprogramtest.Write(t, inRust, document, string(changed))

				_, refusalInGo := goprogramtest.GenerateServer(t, inGo, test.inGo)
				_, refusalInRust := programtest.GenerateCell(t, inRust, test.inRust)

				if fmt.Sprint(refusalInGo) != fmt.Sprint(refusalInRust) {
					t.Errorf("without %s\nGo   %v\nRust %v", strings.TrimSpace(place), refusalInGo, refusalInRust)
				}
			})

			if removed < test.parts {
				t.Errorf("the test removes only %d parts of %s", removed, document)
			}
		})
	}
}
