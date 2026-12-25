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

package main

import "testing"

func TestTheCheckRefusesAnEmptyValueOfARequiredKey(t *testing.T) {
	complete := func() map[string]any {
		return map[string]any{
			"source":      "build/game.exe",
			"destination": "$WIN_OUTPUT_PATH",
			"name":        "game",
			"probeExpect": "ready",
		}
	}

	if output := ValidateMap(complete()); !output.Valid {
		t.Fatalf("the check refuses a complete spec: %v", output.Errors)
	}

	for key, empty := range map[string]any{
		"source":      "",
		"destination": "",
		"name":        "",
		"probeExpect": "",
	} {
		spec := complete()
		spec[key] = empty

		if ValidateMap(spec).Valid {
			t.Errorf("the check accepts an empty %s", key)
		}
	}
}
