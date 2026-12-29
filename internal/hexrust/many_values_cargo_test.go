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

package hexrust_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func TestTheNumberOfValuesOfAToolHasNoEffectOnLint(t *testing.T) {
	t.Parallel()

	root := copyOf(t, tools)
	forgets := "            - name: forget\n"
	paints := forgets + "            - name: paint\n              takes:\n"
	counts := "            - name: count\n              takes:\n"

	for _, value := range []string{"amber", "bronze", "copper", "denim", "ebony", "fawn", "gold", "type"} {
		paints += "                - name: " + value + "\n                  type: string\n"
		counts += "                - name: " + value + "\n                  type: integer\n"
	}

	change(t, root, "controllers.yaml", forgets, paints+counts)
	generateInto(t, root, "driver/idle")

	if out, err := cargo(t, root, "clippy", "--all-targets", "--", "-D", "warnings"); err != nil {
		t.Errorf("a tool with 8 values gives %v\n%s", err, out[max(0, len(out)-4000):])
	}

	if port := programtest.Read(t, root, "src/port/zz_generated_helper_program.rs"); !strings.Contains(port, "::PaintInput)") || !strings.Contains(port, "::CountInput)") {
		t.Errorf("a tool does not take one struct\n%s", port)
	}
}
