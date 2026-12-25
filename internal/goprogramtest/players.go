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

package goprogramtest

import (
	"strings"
	"testing"
)

const playersInRust = "../restrust/testdata/players"

func DeclarePlayers(t *testing.T, root string) {
	t.Helper()

	players := Read(t, playersInRust, "api/players.v1.yaml")
	files := map[string]string{
		"controllers.yaml":    withoutALogin(t, Read(t, playersInRust, "controllers.yaml")),
		"wiring.yaml":         Read(t, playersInRust, "wiring.yaml"),
		"api/players.v1.yaml": strings.Replace(players, between(t, players, "  /places/{name}:\n", "components:\n"), "", 1),
		"api/notes.v1.yaml":   strings.ReplaceAll(Read(t, playersInRust, "api/notes.v1.yaml"), "      x-auth: bearer\n", ""),
	}

	for file, content := range files {
		Write(t, root, file, content)
	}
}

func withoutALogin(t *testing.T, text string) string {
	t.Helper()

	above, _, isCut := strings.Cut(text, "login:\n")
	if !isCut {
		t.Fatal("controllers.yaml of the players holds no login")
	}

	for _, part := range []string{
		"        subject: true\n",
		"      findPlace:\n        input: Place\n        answer: Place\n",
		"    ports:\n      - PlacesClient\n",
	} {
		if !strings.Contains(above, part) {
			t.Fatalf("controllers.yaml of the players does not hold %q", part)
		}

		above = strings.ReplaceAll(above, part, "")
	}

	return above
}

func between(t *testing.T, text, start, end string) string {
	t.Helper()

	from, to := strings.Index(text, start), strings.Index(text, end)
	if from < 0 || to < from {
		t.Fatalf("the text %q does not stand in front of %q", start, end)
	}

	return text[from:to]
}
