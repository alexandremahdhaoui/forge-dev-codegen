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
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	limitOfThePlaces = "--places-client-max-concurrent-calls="
	timeOfThePlaces  = "--places-client-time-limit="
)

func declareTheLimitOfThePlaces(t *testing.T, root string) {
	t.Helper()

	goprogramtest.Change(t, root, "wiring.yaml", goprogramtest.PolicyOfThePlaces, goprogramtest.PolicyOfThePlaces+"          maxConcurrentCalls: 100\n")
}

type countingServer struct {
	url string

	lock  sync.Mutex
	open  int
	most  int
	total int
}

func (s *countingServer) change(by int) {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.open += by
	s.most = max(s.most, s.open)
	s.total += max(by, 0)
}

func (s *countingServer) counted() (most, total int) {
	s.lock.Lock()
	defer s.lock.Unlock()

	return s.most, s.total
}

func startACountingServer(t *testing.T, pause time.Duration) *countingServer {
	t.Helper()

	counting := &countingServer{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		counting.change(1)

		select {
		case <-r.Context().Done():
		case <-time.After(pause):
		}

		counting.change(-1)

		_, _ = io.WriteString(w, `{"name":"home"}`)
	}))
	t.Cleanup(server.Close)

	counting.url = server.URL

	return counting
}

func (p *program) askAtTheSameTime(t *testing.T, count int) (answers []string, took time.Duration) {
	t.Helper()

	answers = make([]string, count)
	started := time.Now()

	var running sync.WaitGroup

	for at := range answers {
		running.Go(func() { answers[at] = send(t, p.players, request("GET", "/places/home", "")) })
	}

	running.Wait()

	return answers, time.Since(started)
}

func faultsOfTheLimit(t *testing.T, p *program) []string {
	t.Helper()

	faults := []string{}

	for limit, want := range map[string]int{limitOfThePlaces + "2": 2, "": 6} {
		server := startACountingServer(t, 300*time.Millisecond)
		arguments := []string{"--places-client-base-url=" + server.url, timeOfThePlaces + "5s"}

		if limit != "" {
			arguments = append(arguments, limit)
		}

		p.start(t, arguments...)

		answers, _ := p.askAtTheSameTime(t, 6)
		if most, total := server.counted(); most != want || total != 6 {
			faults = append(faults, fmt.Sprintf("%q gives %d calls at the same time and %d calls, want %d and 6", limit, most, total, want))
		}

		for _, got := range answers {
			if !strings.HasPrefix(got, "200 ") {
				faults = append(faults, fmt.Sprintf("%q gives the answer %s", limit, got))
			}
		}
	}

	return faults
}

func faultsOfTheWaitingTime(t *testing.T, p *program) []string {
	t.Helper()

	const (
		limit = time.Second
		line  = "calling getPlace: no answer came within the timeLimit of 1s\n"
	)

	faults, server := []string{}, startACountingServer(t, time.Minute)
	p.start(t, "--places-client-base-url="+server.url, timeOfThePlaces+limit.String(), limitOfThePlaces+"1")

	sentBeforeTheLimit := make(chan int, 1)

	time.AfterFunc(limit/2, func() {
		_, total := server.counted()
		sentBeforeTheLimit <- total
	})

	answers, took := p.askAtTheSameTime(t, 3)
	if took < limit || took >= 2*limit {
		faults = append(faults, fmt.Sprintf("three calls take %s with a timeLimit of %s", took, limit))
	}

	if sent := <-sentBeforeTheLimit; sent != 1 {
		faults = append(faults, fmt.Sprintf("%d calls reach a server that never answers, want 1", sent))
	}

	for _, got := range answers {
		if !strings.HasPrefix(got, "500 ") || strings.Contains(got, "maxConcurrentCalls") {
			faults = append(faults, "a call without a free place gives the answer "+got)
		}
	}

	printed := string(must(os.ReadFile(p.stderr)))
	if waiting := programtest.WaitingTimes(printed, "calling getPlace: no answer came within the timeLimit of 1s", 1); strings.Count(printed, line) != 1 || len(waiting) != 2 || strings.Count(printed, "maxConcurrentCalls") != 2 {
		faults = append(faults, fmt.Sprintf("the program prints not one line %q and two lines with the waiting time\n%s", line, printed))
	} else if slices.Min(waiting) <= 0 || slices.Max(waiting) > limit {
		faults = append(faults, fmt.Sprintf("the waiting times %v do not lie between 0 and %s", waiting, limit))
	}

	return faults
}

func bothLanguagesLimitTheConcurrentCalls(t *testing.T, inGo, inRust *program) {
	t.Helper()

	for _, p := range []*program{inGo, inRust} {
		for _, fault := range append(faultsOfTheLimit(t, p), faultsOfTheWaitingTime(t, p)...) {
			t.Errorf("%s: %s", p.language, fault)
		}

		for _, number := range []string{"0", "-1", "4294967296"} {
			command := exec.Command(p.bin, settings(limitOfThePlaces+number, "--health-addr="+programtest.FreeAddress(t))...)
			command.Env = []string{"HOME=" + t.TempDir()}

			const want = "players: reading the parameter places_client_max_concurrent_calls: the number is not from 1 to 4294967295\n"
			if printed, err := command.CombinedOutput(); err == nil || string(printed) != want {
				t.Errorf("%s with %s concurrent calls ends with %v and prints %q, want %q", p.language, number, err, printed, want)
			}
		}
	}

	stream := "HTTP/1.1 200 OK\r\nconnection: close\r\ncontent-type: text/event-stream\r\n\r\n" + silence + "data: {\"name\":\"a\"}\n\n"
	told := map[*program]string{}

	for _, client := range []*program{inGo, inRust} {
		server := startFake(t, time.Second, stream, answer("200 OK", `{"name":"home"}`))
		told[client] = client.ask(t, server.url, call("getPlaceBesideAStream", "home"))
	}

	if want := "home with the id none inside [none], a with the id none inside [none], the end\n"; told[inGo] != told[inRust] || !strings.HasSuffix(told[inGo], want) {
		t.Errorf("a call beside an open stream with one place\nGo   %s\nRust %s\nwant %s", told[inGo], told[inRust], want)
	}
}

func aWrongLimitOfConcurrentCallsIsFound(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const (
		clientInGo   = "internal/adapter/placesclientadapter/zz_generated.client.go"
		clientInRust = "src/adapter/places_client/mod.rs"
	)

	for name, wrong := range map[string]struct {
		program              *program
		file, old, new, want string
	}{
		"Go never waits for a place":        {inGo, clientInGo, "\tif c.places != nil {\n", "\tif c.places != nil && cap(c.places) == 0 {\n", "6 calls at the same time"},
		"Go never frees a place":            {inGo, clientInGo, "defer func() { <-c.places }()", "", "gives the answer 500"},
		"Go never tells the waiting time":   {inGo, clientInGo, "tenths > 0", "tenths > 1000", "two lines with the waiting time"},
		"Rust never waits for a place":      {inRust, clientInRust, "places.acquire().await.ok(),", "places.try_acquire().ok(),", "6 calls at the same time"},
		"Rust never frees a place":          {inRust, clientInRust, "places.acquire().await.ok(),", "places.acquire().await.ok().map(tokio::sync::SemaphorePermit::forget),", "gives the answer 500"},
		"Rust never tells the waiting time": {inRust, clientInRust, "tenths > 0", "tenths > 1000", "two lines with the waiting time"},
	} {
		t.Run(name, func(t *testing.T) {
			right := goprogramtest.Read(t, wrong.program.root, wrong.file)
			goprogramtest.Change(t, wrong.program.root, wrong.file, wrong.old, wrong.new)
			wrong.program.compile(t)

			faults := strings.Join(append(faultsOfTheLimit(t, wrong.program), faultsOfTheWaitingTime(t, wrong.program)...), "\n")
			if !strings.Contains(faults, wrong.want) {
				t.Errorf("the test does not find the mistake, it tells %q, want %q", faults, wrong.want)
			}

			goprogramtest.Write(t, wrong.program.root, wrong.file, right)
		})
	}
}

func (p *program) compile(t *testing.T) {
	t.Helper()

	if p.language == "Go" {
		goprogramtest.Go(t, p.root, "build", "-race", "-o", filepath.Dir(p.bin), "./cmd/players", "./cmd/probe")

		return
	}

	programtest.MustCargo(t, p.root, filepath.Dir(filepath.Dir(p.bin)), "build")
}
