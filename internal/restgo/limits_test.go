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
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

type blockedLogin struct {
	asked   chan struct{}
	release chan struct{}
}

func (b *blockedLogin) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	b.asked <- struct{}{}
	<-b.release
	w.WriteHeader(http.StatusInternalServerError)
}

func answersOfAFullServer(t *testing.T, p *program) map[string]string {
	t.Helper()

	login := &blockedLogin{asked: make(chan struct{}, 1), release: make(chan struct{})}
	server := httptest.NewServer(login)
	t.Cleanup(server.Close)

	p.start(t, "--google-verifier-jwks-url="+server.URL, "--players-open-requests=1", "--rest-open-requests=1")

	whole := request("POST", "/slips/open", slip)

	unfinished, err := net.Dial("tcp", p.players)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = unfinished.Close() }()

	if _, err := io.WriteString(unfinished, whole[:len(whole)-1]); err != nil {
		t.Fatal(err)
	}

	open := make(chan string, 1)
	token := encoded(fields{"typ": "JWT", "kid": "a", "alg": "RS256"}) + "." + encoded(fields{}) + ".YQ"

	go func() { open <- send(t, p.players, request("POST", "/tokens", `{"token":"`+token+`"}`)) }()

	<-login.asked

	answers := map[string]string{
		"a request above the limit":              send(t, p.players, strings.Replace(whole, "Host: a", "Host: a\r\nX-Text: private", 1)),
		"a request with a wrong text":            send(t, p.players, request("POST", "/slips/open", "{")),
		"a path without an operation":            send(t, p.players, request("GET", "/other", "")),
		"a server with a limit of its own":       send(t, p.notes, request("GET", "/authors/guest/notes", "")),
		"/healthz while every request is in use": programtest.Health(p.health, "/healthz"),
		"/readyz while every request is in use":  programtest.Health(p.health, "/readyz"),
	}

	close(login.release)

	answers["the open request"] = <-open

	if _, err := io.WriteString(unfinished, whole[len(whole)-1:]); err != nil {
		t.Fatal(err)
	}

	response, err := http.ReadResponse(bufio.NewReader(unfinished), nil)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = response.Body.Close() }()

	answers["a request whose text ended later"] = response.Status

	events := eventsOf(t, p.notes)
	defer func() { _ = events.Body.Close() }()

	answers["a request beside an open stream"] = send(t, p.notes, request("GET", "/authors/guest/notes", ""))

	return answers
}

func compareTheLimit(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const line = "refusing echoSlip: the limit of 1 openRequests is reached\n"

	compared := comparison{}
	fromGo, fromRust := answersOfAFullServer(t, inGo), answersOfAFullServer(t, inRust)

	for what, start := range map[string]string{
		"a request above the limit":              `503 "{\"type\":\"unavailable\",\"message\":\"too many open requests, try again\"}"`,
		"a request with a wrong text":            "503 ",
		"a path without an operation":            "404 ",
		"a server with a limit of its own":       "200 ",
		"/healthz while every request is in use": programtest.HealthyAnswer,
		"/readyz while every request is in use":  programtest.HealthyAnswer,
		"the open request":                       `503 "{\"type\":\"unavailable\",\"message\":\"the login server is not available`,
		"a request whose text ended later":       "200 OK",
		"a request beside an open stream":        "200 ",
	} {
		compared.check(t, what, fromGo[what], fromRust[what])

		if !strings.HasPrefix(fromGo[what], start) {
			t.Errorf("%s gets %s, want %s", what, fromGo[what], start)
		}
	}

	for _, p := range []*program{inGo, inRust} {
		printed := string(must(os.ReadFile(p.stderr)))
		if strings.Count(printed, line) != 2 || strings.Contains(printed, "private") {
			t.Errorf("%s prints not exactly two lines %q, or the content of a request\n%s", p.language, line, printed)
		}
	}

	for _, number := range []string{"0", "-1", "4294967296"} {
		for _, p := range []*program{inGo, inRust} {
			command := exec.Command(p.bin, settings("--players-open-requests="+number, "--health-addr="+programtest.FreeAddress(t))...)
			command.Env = []string{"HOME=" + t.TempDir()}

			const want = "players: reading the parameter players_open_requests: the number is not from 1 to 4294967295\n"
			if printed, err := command.CombinedOutput(); err == nil || string(printed) != want {
				t.Errorf("%s with %s open requests ends with %v and prints %q, want %q", p.language, number, err, printed, want)
			}
		}
	}
}

func (p *program) megabytes(t *testing.T) int {
	t.Helper()

	status := string(must(os.ReadFile(fmt.Sprintf("/proc/%d/status", p.process.Pid))))
	_, resident, _ := strings.Cut(status, "VmRSS:")
	number, _, _ := strings.Cut(strings.TrimSpace(resident), " ")

	return must(strconv.Atoi(number)) / 1024
}

func memoryWithUnfinishedTexts(t *testing.T, p *program, raw, answer string) (before, most, after int) {
	t.Helper()

	const clients = 300

	before = p.megabytes(t)
	answered, release := make(chan string, clients), make(chan struct{})

	var running sync.WaitGroup

	for range clients {
		running.Go(func() {
			client := dial(t, p.notes)
			defer func() { _ = client.Close() }()

			go func() { _, _ = io.WriteString(client, raw[:len(raw)-1]) }()

			line, _ := bufio.NewReader(client).ReadString('\n')
			answered <- line

			<-release
		})
	}

	for range clients {
		if line := <-answered; !strings.HasPrefix(line, answer) {
			t.Errorf("%s answers an unfinished text with %q, want %q", p.language, line, answer)
		}

		most = max(most, p.megabytes(t))
	}

	close(release)
	running.Wait()

	return before, most, p.megabytes(t)
}

func compareTheMemoryOfStrangers(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const mostMegabytes = 100

	text := `{"links":{},"tone":"calm","text":"` + strings.Repeat("a", 1_900_000) + `"}`

	for name, raw := range map[string]string{
		"no token":      strings.Replace(request("POST", "/notes", text), login+"\r\n", "", 1),
		"a wrong token": request("POST", "/notes", text, "Authorization: Bearer another"),
	} {
		for _, p := range []*program{inGo, inRust} {
			p.start(t)

			before, most, after := memoryWithUnfinishedTexts(t, p, raw, "HTTP/1.1 401 ")
			t.Logf("%s with %s: %d MB before, %d MB with 300 unfinished texts, %d MB after them", p.language, name, before, most, after)

			if most > before+mostMegabytes {
				t.Errorf("%s reads the texts of 300 clients with %s, and uses %d MB instead of %d MB", p.language, name, most, before)
			}
		}
	}
}
