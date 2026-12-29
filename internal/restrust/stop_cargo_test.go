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
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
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
	openFiles     = 600
	openRequests  = 256
	clientsAtOnce = 100
	mostMemory    = 100_000
	listening     = "0A"

	refusedClients           = 20
	slowRefusals             = 2
	longestRefusal           = 250 * time.Millisecond
	questionsAfterTheClients = 20
	aboveTheThreadsOfTokio   = 700

	yes = programtest.HealthyAnswer
	no  = programtest.NotReadyAnswer
)

type running struct {
	command *exec.Cmd
	health  string
	stdout  *bufio.Reader
	urls    []string
	stderr  strings.Builder
}

func start(t *testing.T, target string, words ...string) *running {
	t.Helper()

	r := launch(t, target, programtest.FreeAddress(t), words...)
	r.awaitServers(t)

	return r
}

func launch(t *testing.T, target, health string, words ...string) *running {
	t.Helper()

	r := &running{command: exec.Command(filepath.Join(target, "debug", "players"), words...), health: health}
	r.command.Env = []string{
		"GAME_HEALTH_ADDR=" + health,
		"HOME=" + t.TempDir(),
		"TOKIO_WORKER_THREADS=" + strconv.Itoa(workerThreads),
		"GAME_TICKET_VERIFIER_SECRET_ID=tester",
		"GAME_TICKET_VERIFIER_SECRET_SECRET=only-for-this-test",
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

	r.stdout = bufio.NewReader(stdout)

	return r
}

func (r *running) awaitServers(t *testing.T) {
	t.Helper()

	for range servers {
		line, err := r.stdout.ReadString('\n')
		if err != nil {
			t.Fatalf("the program announced too few servers: %v\n%s", err, r.stderr.String())
		}

		r.urls = append(r.urls, "http://127.0.0.1:"+strings.TrimSpace(strings.TrimPrefix(line, "LISTENING ")))
	}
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

type usage struct{ files, kilobytes int }

func (r *running) used(t *testing.T) usage {
	t.Helper()

	process := filepath.Join("/proc", strconv.Itoa(r.command.Process.Pid))

	files, err := os.ReadDir(filepath.Join(process, "fd"))
	if err != nil {
		t.Fatal(err)
	}

	status, err := os.ReadFile(filepath.Join(process, "status"))
	if err != nil {
		t.Fatal(err)
	}

	_, line, _ := strings.Cut(string(status), "VmRSS:")

	kilobytes, err := strconv.Atoi(strings.Fields(line)[0])
	if err != nil {
		t.Fatal(err)
	}

	return usage{files: len(files), kilobytes: kilobytes}
}

func (r *running) askAndLeave(path string) {
	client, err := net.DialTimeout("tcp", strings.TrimPrefix(r.urls[1], "http://"), stopLimit/10)
	if err != nil {
		return
	}

	_, _ = fmt.Fprintf(client, "GET %s HTTP/1.1\r\nhost: a\r\n\r\n", path)
	_ = client.Close()
}

func (r *running) unacceptedClients(t *testing.T) int64 {
	t.Helper()

	_, port, _ := net.SplitHostPort(strings.TrimPrefix(r.urls[1], "http://"))

	number, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}

	connections, err := os.ReadFile("/proc/net/tcp")
	if err != nil {
		t.Fatal(err)
	}

	for line := range strings.Lines(string(connections)) {
		fields := strings.Fields(line)
		if fields[3] != listening || !strings.HasSuffix(fields[1], fmt.Sprintf(":%04X", number)) {
			continue
		}

		_, queue, _ := strings.Cut(fields[4], ":")

		clients, err := strconv.ParseInt(queue, 16, 64)
		if err != nil {
			t.Fatal(err)
		}

		return clients
	}

	t.Fatalf("no server listens on the port %s", port)

	return 0
}

func (r *running) answerEveryClientThatLeft(t *testing.T) {
	t.Helper()

	for end := time.Now().Add(time.Minute); r.unacceptedClients(t) > 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d clients that left still wait for the server after one minute", r.unacceptedClients(t))
		}
	}

	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: time.Minute}

	for range questionsAfterTheClients {
		answer, err := client.Get(r.urls[1] + "/nothing")
		if err != nil {
			t.Fatal(err)
		}

		_ = answer.Body.Close()
	}
}

func (r *running) takeEveryPlaceAndLeave(t *testing.T, before usage) {
	t.Helper()

	for range openRequests + refusedClients {
		r.askAndLeave("/notes/long")
	}

	r.answerEveryClientThatLeft(t)
	r.awaitOnlyTheMethods(t, before)

	for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if full := r.used(t); full.files < before.files+openRequests {
			t.Fatalf("the program uses %+v with a method in every place, and %+v before", full, before)
		}
	}
}

func (r *running) awaitOnlyTheMethods(t *testing.T, before usage) {
	t.Helper()

	for end := time.Now().Add(time.Minute); r.used(t).files > before.files+openRequests; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the program uses %+v one minute after it refused a client, and %+v before", r.used(t), before)
		}
	}
}

func (r *running) timeOfARefusedClient(t *testing.T, before usage) time.Duration {
	t.Helper()

	asked := time.Now()

	connection, err := net.DialTimeout("tcp", strings.TrimPrefix(r.urls[1], "http://"), time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = connection.Close() }()

	_ = connection.SetDeadline(asked.Add(time.Minute))
	_, _ = fmt.Fprint(connection, "GET /notes/long HTTP/1.1\r\nhost: a\r\n\r\n")
	_ = connection.(*net.TCPConn).CloseWrite()

	answer, err := io.ReadAll(connection)
	if err != nil || !strings.HasPrefix(string(answer), "HTTP/1.1 503") {
		t.Fatalf("a client without a place gets %q and %v, want the status 503", answer, err)
	}

	r.awaitOnlyTheMethods(t, before)

	return time.Since(asked)
}

func checkClientsWithoutAPlace(t *testing.T, target string) {
	t.Helper()

	r := start(t, target)
	before := r.used(t)
	r.takeEveryPlaceAndLeave(t, before)

	var times []time.Duration
	for range refusedClients {
		times = append(times, r.timeOfARefusedClient(t, before))
	}

	slices.Sort(times)
	t.Logf("%d refused clients need %s", refusedClients, times)

	if longest := times[refusedClients-1-slowRefusals]; longest > longestRefusal {
		t.Errorf("the server keeps more than %d of %d refused clients for %s or longer, want at most %s", slowRefusals, refusedClients, longest, longestRefusal)
	}
}

func checkManyOpenRequests(t *testing.T, target string) {
	t.Helper()

	arrived, release := make(chan struct{}, aboveTheThreadsOfTokio), make(chan struct{})
	behind := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		arrived <- struct{}{}
		<-release

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"name":"a"}`)
	}))
	t.Cleanup(behind.Close)

	r := start(t, target, "--places-client-base-url="+behind.URL, "--places-client-time-limit=1m", fmt.Sprintf("--players-open-requests=%d", aboveTheThreadsOfTokio))

	ask := func() int {
		answer, err := http.Get(r.urls[0] + "/places/a")
		if err != nil {
			return 0
		}

		_ = answer.Body.Close()

		return answer.StatusCode
	}

	statuses := make(chan int, aboveTheThreadsOfTokio)
	for range aboveTheThreadsOfTokio {
		go func() { statuses <- ask() }()
	}

	timeout := time.After(time.Minute)

	for at := range aboveTheThreadsOfTokio {
		select {
		case <-arrived:
		case <-timeout:
			close(release)
			t.Fatalf("only %d requests of %d run at the same time", at, aboveTheThreadsOfTokio)
		}
	}

	if status := ask(); status != http.StatusServiceUnavailable {
		t.Errorf("one request more gets the status %d, want 503", status)
	}

	for _, path := range []string{"/healthz", "/readyz"} {
		if got := programtest.Health(r.health, path); got != yes {
			t.Errorf("%s answers %q while every request is in use, want %q", path, got, yes)
		}
	}

	close(release)

	for range aboveTheThreadsOfTokio {
		if status := <-statuses; status != http.StatusOK {
			t.Errorf("an open request gets the status %d, want 200", status)
		}
	}
}

func TestTheProgramStopsInTimeAndHidesNoFailureOfAServer(t *testing.T) {
	root := programtest.Copy(t, program)
	programtest.Change(t, root, "src/controller/note_controller.rs",
		"fn find(&self, ports: &NotePorts, input: FindNote) -> Result<Note, ControllerError> {",
		"fn find(&self, ports: &NotePorts, input: FindNote) -> Result<Note, ControllerError> {\n        std::thread::sleep(std::time::Duration::from_secs(if input.id == \"short\" { 3 } else { 100 }));\n")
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

	t.Run("a server works on as many requests as the setting says and stays healthy", func(t *testing.T) { checkManyOpenRequests(t, target) })

	t.Run("clients that left keep every place, and the server keeps no client that it refused", func(t *testing.T) { checkClientsWithoutAPlace(t, target) })

	t.Run("clients that left use at most the places of the open requests, and the server answers after them", func(t *testing.T) {
		r := start(t, target)
		before := r.used(t)

		if out, err := exec.Command("prlimit", "--pid", strconv.Itoa(r.command.Process.Pid), fmt.Sprintf("--nofile=%d", openFiles)).CombinedOutput(); err != nil {
			t.Fatalf("limiting the open files: %v\n%s", err, out)
		}

		var clients sync.WaitGroup

		for end := time.Now().Add(2 * stopLimit); time.Now().Before(end); clients.Wait() {
			for range clientsAtOnce {
				clients.Go(func() { r.askAndLeave("/notes/short") })
			}
		}

		var samples []usage

		for end := time.Now().Add(stopLimit); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			samples = append(samples, r.used(t))
		}

		slices.SortFunc(samples, func(a, b usage) int { return a.files - b.files })
		busy := samples[len(samples)/2]
		r.answerEveryClientThatLeft(t)
		answered := r.used(t)
		t.Logf("before %+v, with clients that left %+v, after an answer to each of them %+v", before, busy, answered)

		if busy.files < before.files+openRequests/2 || busy.kilobytes > before.kilobytes+mostMemory {
			t.Errorf("the program uses %+v with clients that left, and %+v before", busy, before)
		}

		if answered.files > before.files+openRequests+clientsAtOnce || answered.kilobytes > before.kilobytes+mostMemory {
			t.Errorf("the program uses %+v after an answer to each client that left, and %+v before", answered, before)
		}

		for end := time.Now().Add(time.Minute); r.used(t).files > before.files+10 && time.Now().Before(end); {
			time.Sleep(100 * time.Millisecond)
		}

		if after := r.used(t); after.files > before.files+10 {
			t.Errorf("the program uses %+v after the methods, and %+v before", after, before)
		}

		for path, want := range map[string]int{"/nothing": http.StatusNotFound, "/notes/short": http.StatusNotFound} {
			status := 0

			for end := time.Now().Add(time.Minute); status != want && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
				answer, err := http.Get(r.urls[1] + path)
				if err != nil {
					t.Fatal(err)
				}

				_ = answer.Body.Close()
				status = answer.StatusCode
			}

			if status != want {
				t.Errorf("%s answers %d after the clients that left, want %d", path, status, want)
			}
		}
	})

	t.Run("only the time limit ends a call to a silent server", func(t *testing.T) {
		const longerThanEachHiddenLimit = 10 * time.Minute

		silent := programtest.SilentServer(t)
		r := start(t, target, "--places-client-base-url=http://"+silent, fmt.Sprintf("--places-client-time-limit=%.0fs", longerThanEachHiddenLimit.Seconds()))

		client, err := net.Dial("tcp", strings.TrimPrefix(r.urls[0], "http://"))
		if err != nil {
			t.Fatal(err)
		}

		defer func() { _ = client.Close() }()

		if _, err := io.WriteString(client, "GET /places/a HTTP/1.1\r\nhost: a\r\n\r\n"); err != nil {
			t.Fatal(err)
		}

		if limit := programtest.LimitOfTheConnection(t, r.command.Process.Pid, silent); limit != programtest.NoLimit && limit < longerThanEachHiddenLimit {
			t.Errorf("the connection ends after %s with a timeLimit of %s", limit, longerThanEachHiddenLimit)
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

		for _, path := range []string{"/healthz", "/readyz"} {
			programtest.AwaitHealth(t, r.health, path, yes)
		}

		for path, want := range map[string]string{
			"/readyz?verbose": yes,
			"/notes/a":        "404 Not Found: not found",
			"/":               "404 Not Found: not found",
		} {
			if got := programtest.Health(r.health, path); got != want {
				t.Errorf("%s answers %q, want %q", path, got, want)
			}
		}

		if answer, err := http.Head("http://" + r.health + "/healthz"); err != nil || answer.StatusCode != http.StatusOK || answer.ContentLength != int64(len("ok")) {
			t.Errorf("a question for the head only gets %+v and %v", answer, err)
		}

		silent, err := net.Dial("tcp", r.health)
		if err != nil {
			t.Fatal(err)
		}

		if err := silent.SetReadDeadline(time.Now().Add(tolerance)); err != nil {
			t.Fatal(err)
		}

		if size, err := silent.Read(make([]byte, 1)); size != 0 || !errors.Is(err, io.EOF) {
			t.Errorf("a client that asks nothing keeps its connection: %v", err)
		}

		asked := make(chan [2]string)

		go func() {
			time.Sleep(time.Second)
			asked <- [2]string{programtest.Health(r.health, "/healthz"), programtest.Health(r.health, "/readyz")}
		}()

		defer func() {
			if got, want := <-asked, [2]string{yes, no}; got != want {
				t.Errorf("after the signal the health checks answer %q, want %q", got, want)
			}
		}()

		if code, took := r.stop(t); code != 0 || took < stopLimit-tolerance || took > stopLimit+tolerance {
			t.Errorf("the program ends with %d after %s and prints %q", code, took, r.stderr.String())
		}
	})

	programtest.Change(t, root, "src/driver/rest/mod.rs", "ended.map_err(",
		`ended.and(Err(std::io::Error::other("the listener broke"))).map_err(`)
	programtest.Change(t, root, "src/bin/zz_generated_players.rs", "    let stopped = stop_after_a_signal(",
		"    std::thread::sleep(std::time::Duration::from_secs(2));\n    let stopped = stop_after_a_signal(")
	programtest.MustCargo(t, root, target, "build")

	t.Run("the program lives before its servers listen and takes requests only afterwards", func(t *testing.T) {
		r := launch(t, target, programtest.FreeAddress(t))

		if got := programtest.FirstHealth(t, r.health, "/readyz"); got != no {
			t.Errorf("/readyz answers %q before a server listens, want %q", got, no)
		}

		if got := programtest.Health(r.health, "/healthz"); got != yes {
			t.Errorf("/healthz answers %q, want %q", got, yes)
		}

		r.awaitServers(t)
		programtest.AwaitHealth(t, r.health, "/readyz", yes)
	})

	t.Run("an address that another program uses ends the program with the names of the setting", func(t *testing.T) {
		taken, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}

		defer func() { _ = taken.Close() }()

		r := launch(t, target, taken.Addr().String())
		_ = r.command.Wait()

		want := "players: starting the health checks, which read --health-addr, GAME_HEALTH_ADDR or the config file: Address already in use"
		if got := r.stderr.String(); r.command.ProcessState.ExitCode() != 1 || !strings.HasPrefix(got, want) {
			t.Errorf("the program ends with %s and prints %q, want %q", r.command.ProcessState, got, want)
		}
	})

	t.Run("a server that fails after the signal gives exit code 1 and its cause", func(t *testing.T) {
		r := start(t, target)

		code, _ := r.stop(t)
		if code != 1 || !strings.Contains(r.stderr.String(), "the listener broke") {
			t.Errorf("the program ends with %d and prints %q", code, r.stderr.String())
		}
	})
}
