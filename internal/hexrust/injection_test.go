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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func TestEachPortThatCanFailNamesItsCallsAndItsErrors(t *testing.T) {
	files, err := generate(t, copyOfTheProgram(t), cellsOfTheProgram...)
	if err != nil {
		t.Fatal(err)
	}

	_, calls, _ := strings.Cut(files["src/types/zz_generated_injection.rs"], "const CALLS: &[(&str, &[&str])] = &[\n")
	calls, _, _ = strings.Cut(calls, "];")

	const want = `    ("ChatStore.put", &["failure", "duplicate"]),
    ("ChatStore.get", &["failure"]),
    ("ChatStore.delete", &["failure", "missing"]),
    ("ChatStore.getByReference", &["failure"]),
    ("ChatStore.pageAll", &["failure"]),
    ("ChatEventSubscribe.subscribe", &["failure"]),
    ("ChatEventSubscribe.publish", &["failure"]),
    ("PassStore.put", &["failure", "duplicate"]),
    ("PassStore.update", &["failure", "duplicate", "missing"]),
    ("PassStore.get", &["failure"]),
    ("PassStore.delete", &["failure", "missing"]),
    ("PassStore.getByCode", &["failure"]),
    ("Clock.now", &["failure", "refused"]),
    ("Clock.elapsed", &["failure", "refused"]),
    ("IdentityClient.verifyTicket", &["failure", "authentication", "authorization", "notFound", "invalid", "semantic", "rateLimited", "unavailable", "notImplemented"]),
    ("TicketVerifier.verify", &["failure", "refused"]),
`
	if calls != want {
		t.Errorf("the calls are\n%s\nwant\n%s", calls, want)
	}
}

func TestNoTextOfAnInjectedErrorHoldsTheWish(t *testing.T) {
	root := copyOfTheProgram(t)
	programtest.Set(t, root, clientFile, "provides adapters 0 ports", "- TokenSource")
	programtest.Write(t, root, clientFile, programtest.Read(t, root, clientFile)+`
    - name: fixed_token
      type: FixedToken
      module: adapter::identity_client
      implements: TokenSource
`)

	files, err := generate(t, root, cellsOfTheProgram...)
	if err != nil {
		t.Fatal(err)
	}

	layers := 0

	for path, content := range files {
		if !strings.HasSuffix(path, "_injected.rs") {
			continue
		}

		layers++

		if strings.Contains(content, "source.to_string()") {
			t.Errorf("%s writes the wish into a text that a server can send", path)
		}
	}

	for _, port := range []string{"ticket_verifier", "token_source"} {
		if want := `reason: "a test injects this error".to_string()`; !strings.Contains(files["src/adapter/zz_generated_"+port+"_injected.rs"], want) {
			t.Errorf("the layer of %s needs %s", port, want)
		}
	}

	if layers != 7 {
		t.Errorf("the program has %d layers, want 7", layers)
	}
}

func TestACellWithTheDirectoryOfTheInjectionIsRefused(t *testing.T) {
	root := copyOfTheTool(t, [3]string{"forge-dev.yaml", "driver/rest", "driver/injection"}, [3]string{wiringFile, "  rest:\n", "  injection:\n"})
	if err := os.Rename(filepath.Join(root, "src/driver/rest"), filepath.Join(root, "src/driver/injection")); err != nil {
		t.Fatal(err)
	}

	files, err := programtest.GenerateCell(t, root, "driver/injection")
	if err != nil {
		t.Fatal(err)
	}

	programtest.Write(t, root, "src/driver/injection/zz_generated_cell.yaml", files["src/driver/injection/zz_generated_cell.yaml"])

	const want = `mounting cell "driver/injection": hexagonal-rust writes this directory itself, rename the cell`
	if _, err := programtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}

func TestAProgramWithoutTheKeyHoldsNoTraceOfTheInjection(t *testing.T) {
	root := copyOfTheProgram(t)
	programtest.Set(t, root, wiringFile, "injectErrors", "")

	files, err := generate(t, root, cellsOfTheProgram...)
	if err != nil {
		t.Fatal(err)
	}

	for path, content := range files {
		if strings.Contains(path+content, "inject") {
			t.Errorf("%s names the injection", path)
		}
	}
}

func TestTheConfigSwitchesTheInjectionOffByDefault(t *testing.T) {
	files, err := generate(t, copyOfTheProgram(t), cellsOfTheProgram...)
	if err != nil {
		t.Fatal(err)
	}

	const want = "        inject_errors:\n          default: false\n"
	if spec := files[filepath.Clean(hexrust.ConfigSpecFile)]; !strings.Contains(spec, want) || !strings.Contains(spec, "x-env: SOCIAL_INJECT_ERRORS") {
		t.Errorf("the config spec is\n%s", spec)
	}
}
