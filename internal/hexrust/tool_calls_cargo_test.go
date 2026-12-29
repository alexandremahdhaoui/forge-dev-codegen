// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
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

const tools = "testdata/tools"

func TestAToolCallKeepsItsContract(t *testing.T) {
	t.Parallel()

	root := copyOf(t, tools)
	generateInto(t, root, "driver/idle")

	out, err := cargo(t, root, "test")
	if err != nil {
		t.Fatalf("cargo test: %v\n%s", err, out)
	}

	if _, summary, _ := strings.Cut(out, "Running tests/tool_calls.rs"); !strings.Contains(summary, "test result: ok. 21 passed") {
		t.Errorf("the contract did not run its 21 tests\n%s", out)
	}

	const slow = "/helper: no answer came within the timeLimit of 1.5s\n"
	if out, _ := cargo(t, root, "test", "--test", "tool_calls", "a_program_that_never_answers", "--", "--nocapture"); strings.Count(out, slow) != 1 || !strings.Contains(out, "calling the tool lint of ") {
		t.Errorf("a call that ends at its limit prints not exactly one line that ends with %q\n%s", slow, out)
	}

	if out, err := cargo(t, root, "clippy", "--all-targets", "--", "-D", "warnings"); err != nil {
		t.Fatalf("cargo clippy: %v\n%s", err, out)
	}

	programtest.CheckLayers(t, root)
}

func TestAToolPortWithoutItsCrateIsRefusedByName(t *testing.T) {
	root := copyOf(t, tools)
	change(t, root, "Cargo.toml", "serde_json = { version = \"1\", features = [\"float_roundtrip\"] }\n", "")

	const want = "names no serde_json under [dependencies]"
	if _, err := generate(t, root, "driver/idle"); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}
