// Copyright 2024 Alexandre Mahdhaoui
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

package restrust_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const program = "testdata/players"

func TestTheProgramAnswersOverHTTPAsItsDocumentsSay(t *testing.T) {
	root := programtest.Copy(t, program)
	addTheDeepestPatterns(t, root)
	programtest.Build(t, root)
	target := t.TempDir()

	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")
	programtest.MustCargo(t, root, target, "test")

	const cause = "ControllerError(Unavailable {"
	if printed := programtest.MustCargo(t, root, target, "test", "--test", "notes", "a_busy_database", "--", "--nocapture"); !strings.Contains(printed, cause) {
		t.Errorf("the server never prints the cause %s of the status 503\n%s", cause, printed)
	}

	printed := programtest.MustCargo(t, root, target, "test", "--test", "notes", "a_call_to_a_silent_server", "--", "--nocapture")
	for _, operation := range []string{"findNote", "writeNote", "watchNotes"} {
		line := "calling " + operation + ": no answer came within the timeLimit of 500ms\n"
		if strings.Count(printed, line) != 1 {
			t.Errorf("the client does not print exactly one line %q\n%s", line, printed)
		}
	}

	const refusal = "refusing getPlace: the limit of 256 openRequests is reached\n"
	if printed := programtest.MustCargo(t, root, target, "test", "--test", "busy", "a_server_refuses_each_request", "--", "--nocapture"); !strings.Contains(printed, refusal) || strings.Contains(printed, "secret-place") {
		t.Errorf("the server does not print %q, or it prints the content of a request\n%s", refusal, printed)
	}

	if strings.Contains(printed, "secret text") || strings.Contains(printed, "ticket-of-bob") {
		t.Errorf("the client prints the content of a request\n%s", printed)
	}

	programtest.CheckLayers(t, root)

	const (
		driver = "src/driver/players/mod.rs"
		open   = "    let _connection = zz_generated_connection::keep_open(connection, running.unanswered.clone());\n"
	)

	right := programtest.Read(t, root, driver)
	waiting := strings.ReplaceAll(right, open, open+"    tokio::time::sleep(std::time::Duration::from_secs(4)).await;\n")

	if waiting == right {
		t.Fatalf("no handler of %s contains %q", driver, open)
	}

	programtest.Write(t, root, driver, waiting)
	programtest.MustCargo(t, root, target, "test", "--test", "busy", "a_handler_whose_client_left")

	const (
		stopsOthers = "a_method_or_a_login_that_waits_on_each_worker_thread_does_not_stop_another_request"
		calls       = "tokio::task::block_in_place("
		blocking    = "\nfn blocking<T>(work: impl FnOnce() -> T) -> T {\n    work()\n}\n"
	)

	if !strings.Contains(right, calls) {
		t.Fatalf("no handler of %s contains %q", driver, calls)
	}

	programtest.Write(t, root, driver, strings.ReplaceAll(right, calls, "blocking(")+blocking)

	if out, err := programtest.Cargo(t, root, target, "test", "--test", "busy", "--", "--exact", stopsOthers); err == nil || !strings.Contains(out, stopsOthers+" ... FAILED") {
		t.Errorf("the test %s accepts a method that blocks a worker thread: %v\n%s", stopsOthers, err, out)
	}
}
