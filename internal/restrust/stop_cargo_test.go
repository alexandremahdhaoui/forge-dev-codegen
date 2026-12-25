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

package restrust_test

import (
	"bufio"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	servers       = 2
	workerThreads = 2
	stopLimit     = 5 * time.Second
	tolerance     = 3 * time.Second
	quickSignals  = 20
)

type running struct {
	command *exec.Cmd
	urls    []string
	stderr  strings.Builder
}

func start(t *testing.T, target string) *running {
	t.Helper()

	r := &running{command: exec.Command(filepath.Join(target, "debug", "players"))}
	r.command.Env = []string{
		"HOME=" + t.TempDir(),
		"TOKIO_WORKER_THREADS=" + strconv.Itoa(workerThreads),
		"PLAYERS_TICKET_VERIFIER_SECRET_ID=tester",
		"PLAYERS_TICKET_VERIFIER_SECRET_SECRET=only-for-this-test",
	}
	r.command.Stderr = &r.stderr

	stdout, err := r.command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := r.command.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = r.command.Process.Kill() })

	lines := bufio.NewReader(stdout)

	for range servers {
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatalf("the program announced too few servers: %v\n%s", err, r.stderr.String())
		}

		r.urls = append(r.urls, "http://127.0.0.1:"+strings.TrimSpace(strings.TrimPrefix(line, "LISTENING ")))
	}

	return r
}

func (r *running) stop(t *testing.T) (int, time.Duration) {
	t.Helper()

	sent := time.Now()
	if err := r.command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	timer := time.AfterFunc(4*stopLimit, func() { _ = r.command.Process.Kill() })
	defer timer.Stop()

	_ = r.command.Wait()

	return r.command.ProcessState.ExitCode(), time.Since(sent)
}

func TestTheProgramStopsInTimeAndHidesNoFailureOfAServer(t *testing.T) {
	root := programtest.Copy(t, program)
	programtest.Change(t, root, "src/controller/note_controller.rs",
		"fn find(&self, input: FindNote) -> Result<Note, ControllerError> {",
		"fn find(&self, input: FindNote) -> Result<Note, ControllerError> {\n        std::thread::sleep(std::time::Duration::from_secs(100));\n")
	programtest.Build(t, root)
	target := t.TempDir()
	programtest.MustCargo(t, root, target, "build")

	t.Run("a signal directly after the start is no failure", func(t *testing.T) {
		for range quickSignals {
			r := start(t, target)

			if code, took := r.stop(t); code != 0 || took > tolerance {
				t.Fatalf("the program ends with %d after %s and prints %q", code, took, r.stderr.String())
			}
		}
	})

	t.Run("every server keeps the trace of the client and answers its own span", func(t *testing.T) {
		const parent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"

		for _, url := range start(t, target).urls {
			request, err := http.NewRequest(http.MethodGet, url+"/nothing", nil)
			if err != nil {
				t.Fatal(err)
			}

			request.Header.Set("traceparent", parent)

			answer, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}

			_ = answer.Body.Close()

			got := answer.Header.Get("traceparent")
			if len(got) != len(parent) || got[:36] != parent[:36] || got == parent {
				t.Errorf("%s answers the trace %q to %q", url, got, parent)
			}
		}
	})

	t.Run("controllers that block every thread never delay the end", func(t *testing.T) {
		r := start(t, target)

		for range 2 * workerThreads {
			for _, url := range r.urls {
				go func() {
					if answer, err := http.Get(url + "/notes/a"); err == nil {
						_ = answer.Body.Close()
					}
				}()
			}
		}

		time.Sleep(time.Second)

		if code, took := r.stop(t); code != 0 || took < stopLimit-tolerance || took > stopLimit+tolerance {
			t.Errorf("the program ends with %d after %s and prints %q", code, took, r.stderr.String())
		}
	})

	programtest.Change(t, root, "src/driver/rest/mod.rs", "ended.map_err(",
		`ended.and(Err(std::io::Error::other("the listener broke"))).map_err(`)
	programtest.MustCargo(t, root, target, "build")

	t.Run("a server that fails after the signal gives exit code 1 and its cause", func(t *testing.T) {
		r := start(t, target)

		code, _ := r.stop(t)
		if code != 1 || !strings.Contains(r.stderr.String(), "the listener broke") {
			t.Errorf("the program ends with %d and prints %q", code, r.stderr.String())
		}
	})
}
