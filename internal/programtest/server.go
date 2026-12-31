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
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"slices"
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
	longestFreeStop    = longestStop - time.Second
	longestSlowRequest = 5 * time.Second
	longestLife        = 10 * time.Minute
	mostMegabytes      = 300
)

type Server struct {
	Command func() *exec.Cmd
	Prefix  string
	Hold    func(t *testing.T, address string) (finish func(t *testing.T))

	StartsSlowly bool
	Log          []string
}

func (s Server) launch(t *testing.T, health string) (*exec.Cmd, *bufio.Reader, *strings.Builder) {
	t.Helper()

	var complaints strings.Builder

	command := s.Command()
	command.Env = slices.Concat(os.Environ(), []string{s.Prefix + "_ADDR=127.0.0.1:0", s.Prefix + "_HEALTH_ADDR=" + health}, command.Env)
	command.Stderr = &complaints

	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	timer := time.AfterFunc(longestLife, func() { _ = command.Process.Kill() })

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

	checkRawRequests(t, health)

	second, _, reason := s.launch(t, health)
	if err := second.Wait(); err == nil || !strings.Contains(reason.String(), s.Prefix+"_HEALTH_ADDR") || !strings.Contains(strings.ToLower(reason.String()), "address already in use") {
		t.Errorf("a second server with the same address ends with %v and prints %q", err, reason)
	}

	free, outputOfTheFree, complaintsOfTheFree := s.launch(t, FreeAddress(t))
	if _, err := outputOfTheFree.ReadString('\n'); err != nil {
		t.Fatalf("the server without an open request announces nothing: %v\n%s", err, complaintsOfTheFree)
	}

	finish := s.Hold(t, "127.0.0.1:"+strings.TrimSpace(strings.TrimPrefix(line, "LISTENING ")))

	time.Sleep(pauseOfThePerson)

	if used := Megabytes(t, running.Process.Pid, HighestMemory); used > mostMegabytes {
		t.Errorf("the server used %d megabytes", used)
	}

	signalled := time.Now()

	for _, server := range []*exec.Cmd{free, running} {
		if err := server.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
	}

	endOfTheFree := make(chan time.Duration, 1)

	go func() {
		_ = free.Wait()

		endOfTheFree <- time.Since(signalled)
	}()

	time.Sleep(pauseOfThePerson)

	for path, want := range map[string]string{"/healthz": HealthyAnswer, "/readyz": NotReadyAnswer} {
		if got := Health(health, path); got != want {
			t.Errorf("after the signal %s answers %q, want %q", path, got, want)
		}
	}

	finish(t)

	_ = running.Wait()

	took, tookOfTheFree := time.Since(signalled), <-endOfTheFree
	t.Logf("the server ends %s after the signal, and a server without an open request after %s", took, tookOfTheFree)

	if tookOfTheFree > longestFreeStop {
		t.Errorf("a server without an open request ends %s after the signal", tookOfTheFree)
	}

	if took > tookOfTheFree+longestStop+toleranceOfTheStop {
		t.Errorf("the server ends %s after the signal, and a server without an open request after %s", took, tookOfTheFree)
	}

	printed := BodiesOf(t, complaints.String())

	for _, body := range s.Log {
		if !strings.Contains(printed, body+"\n") {
			t.Errorf("the log lacks the line %q\n%s", body, complaints)
		}
	}
}

func checkRawRequests(t *testing.T, address string) {
	t.Helper()

	for request, want := range map[string]struct {
		status string
		bodies []string
	}{
		"HEAD /healthz HTTP/1.1\r\nHost: a\r\n\r\n":                            {" 200 ", []string{""}},
		"POST /healthz HTTP/1.1\r\nHost: a\r\nContent-Length: 3\r\n\r\nabc":    {" 200 ", []string{"ok"}},
		"OPTIONS /readyz HTTP/1.1\r\nHost: a\r\n\r\n":                          {" 200 ", []string{"ok"}},
		"nonsense-of-the-client\r\n\r\n":                                       {" 40", []string{"", "not found", "400 Bad Request"}},
		"GET /healthz HTTP/1.1\r\nHost: a\r\nX: " + strings.Repeat("a", 1<<16): {"", []string{"", "431 Request Header Fields Too Large"}},
	} {
		answer, isOver := rawAnswer(t, address, request, 0)

		_, body, _ := strings.Cut(answer, "\r\n\r\n")
		if !isOver || !strings.Contains(answer, want.status) || !slices.Contains(want.bodies, body) {
			t.Errorf("the request %.60q gets %q, want the status%sand one of the texts %q", request, answer, want.status, want.bodies)
		}
	}

	for name, request := range map[string]string{"nothing": "", "one byte after another": "GET /healthz HTTP/1.1\r\n"} {
		if answer, isOver := rawAnswer(t, address, request, pauseOfThePerson); !isOver {
			t.Errorf("a client that sends %s keeps its connection and gets %q", name, answer)
		}
	}
}

func rawAnswer(t *testing.T, address, request string, pause time.Duration) (string, bool) {
	t.Helper()

	connection, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = connection.Close() }()

	longest := longestWait
	if pause > 0 {
		longest = longestSlowRequest
	}

	if err := connection.SetDeadline(time.Now().Add(longest)); err != nil {
		t.Fatal(err)
	}

	go func() {
		if pause == 0 {
			_, _ = connection.Write([]byte(request))

			return
		}

		for _, letter := range []byte(request) {
			if _, err := connection.Write([]byte{letter}); err != nil {
				return
			}

			time.Sleep(pause)
		}
	}()

	answer, err := io.ReadAll(connection)

	return string(answer), !errors.Is(err, os.ErrDeadlineExceeded)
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
