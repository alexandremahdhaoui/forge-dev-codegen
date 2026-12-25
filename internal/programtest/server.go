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

package programtest

import (
	"bufio"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	HealthyAnswer  = "200 OK: ok"
	NotReadyAnswer = "500 Internal Server Error: not ready"

	missingAnswer      = "404 Not Found: not found"
	pauseOfThePerson   = 500 * time.Millisecond
	longestStop        = 5 * time.Second
	toleranceOfTheStop = 5 * time.Second
)

type Server struct {
	Command func() *exec.Cmd
	Prefix  string
	Hold    func(t *testing.T, address string) (finish func(t *testing.T))

	StartsSlowly bool
}

func (s Server) launch(t *testing.T, health string) (*exec.Cmd, *bufio.Reader, *strings.Builder) {
	t.Helper()

	var complaints strings.Builder

	command := s.Command()
	command.Env = append(os.Environ(), s.Prefix+"_ADDR=127.0.0.1:0", s.Prefix+"_HEALTH_ADDR="+health)
	command.Stderr = &complaints

	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	timer := time.AfterFunc(time.Minute, func() { _ = command.Process.Kill() })

	t.Cleanup(func() {
		timer.Stop()

		_ = command.Process.Kill()
	})

	return command, bufio.NewReader(stdout), &complaints
}

func (s Server) Check(t *testing.T) {
	t.Helper()

	health := FreeAddress(t)
	running, output, complaints := s.launch(t, health)

	if s.StartsSlowly {
		if got := FirstHealth(t, health, "/readyz"); got != NotReadyAnswer {
			t.Errorf("/readyz answers %q before the server takes requests, want %q", got, NotReadyAnswer)
		}
	}

	line, err := output.ReadString('\n')
	if err != nil {
		_ = running.Wait()

		t.Fatalf("the server announces nothing: %v\n%s", err, complaints)
	}

	for path, want := range map[string]string{
		"/healthz": HealthyAnswer, "/readyz": HealthyAnswer, "/readyz?verbose": HealthyAnswer, "/": missingAnswer, "/words": missingAnswer,
	} {
		AwaitHealth(t, health, path, want)
	}

	second, _, reason := s.launch(t, health)
	if err := second.Wait(); err == nil || !strings.Contains(reason.String(), s.Prefix+"_HEALTH_ADDR") || !strings.Contains(strings.ToLower(reason.String()), "address already in use") {
		t.Errorf("a second server with the same address ends with %v and prints %q", err, reason)
	}

	finish := s.Hold(t, "127.0.0.1:"+strings.TrimSpace(strings.TrimPrefix(line, "LISTENING ")))

	time.Sleep(pauseOfThePerson)

	signalled := time.Now()
	if err := running.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	time.Sleep(pauseOfThePerson)

	for path, want := range map[string]string{"/healthz": HealthyAnswer, "/readyz": NotReadyAnswer} {
		if got := Health(health, path); got != want {
			t.Errorf("after the signal %s answers %q, want %q", path, got, want)
		}
	}

	finish(t)

	_ = running.Wait()

	if took := time.Since(signalled); took > longestStop+toleranceOfTheStop {
		t.Errorf("the server ends %s after the signal", took)
	}
}

func SlowRequest(path, want string) func(t *testing.T, address string) func(t *testing.T) {
	return func(_ *testing.T, address string) func(t *testing.T) {
		answered := make(chan string, 1)

		go func() { answered <- Health(address, path) }()

		return func(t *testing.T) {
			t.Helper()

			if got := <-answered; got != want {
				t.Errorf("the request that was open at the signal gets %q, want %q", got, want)
			}
		}
	}
}
