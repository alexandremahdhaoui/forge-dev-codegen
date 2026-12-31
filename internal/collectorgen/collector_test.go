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

package collectorgen_test

import (
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/collectorgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/collectortest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	longestWait = time.Minute
	oneLook     = 20 * time.Millisecond

	callsOfTheDefaultQueue = 1000
)

var (
	fewestEvents = flag.Int("events", 300, "how many events the kill test sends at least")

	idRe = regexp.MustCompile(`event-\d+-end`)
)

type store struct {
	*httptest.Server
	isAway atomic.Bool
	lock   sync.Mutex
	times  map[string]int
}

func newStore(t *testing.T) *store {
	t.Helper()

	s := &store{times: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.isAway.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}

		text, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Errorf("the collector sent no compressed text: %v", err)

			return
		}

		content, err := io.ReadAll(text)
		if err != nil {
			return
		}

		s.lock.Lock()
		defer s.lock.Unlock()

		for _, id := range idRe.FindAllString(string(content), -1) {
			s.times[id]++
		}
	}))
	t.Cleanup(s.Close)

	return s
}

func (s *store) received() map[string]int {
	s.lock.Lock()
	defer s.lock.Unlock()

	return maps.Clone(s.times)
}

type collector struct {
	addr, directory, settings string
	process                   *exec.Cmd
	log                       *os.File
}

func newCollector(t *testing.T, storeURL string) *collector {
	t.Helper()

	c := &collector{addr: programtest.FreeAddress(t), directory: filepath.Join(t.TempDir(), "observability")}

	c.settings = t.TempDir()
	for path, content := range filesOf(t, fmt.Sprintf(`addr: %s
directory: %s
exporters:
  - name: fast-store
    url: %s
    signals:
      - events
      - metrics
      - traces
`, c.addr, c.directory, storeURL)) {
		programtest.Write(t, c.settings, path, content)
	}

	var err error
	if c.log, err = os.Create(filepath.Join(c.settings, "log")); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		c.kill()

		if printed, err := os.ReadFile(c.log.Name()); err == nil && t.Failed() {
			t.Logf("the collector printed\n%.4000s", printed)
		}

		_ = c.log.Close()
	})

	return c
}

func (c *collector) run(t *testing.T, file string, environment ...string) {
	t.Helper()

	c.process = exec.Command(collectortest.Program(t), "--config="+filepath.Join(c.settings, file), "--set=service.telemetry.metrics.level=none")
	c.process.Env = append(os.Environ(), environment...)
	c.process.Stdout, c.process.Stderr = c.log, c.log

	if err := c.process.Start(); err != nil {
		t.Fatalf("starting the collector: %v", err)
	}
}

func (c *collector) start(t *testing.T) {
	t.Helper()

	c.run(t, collectorgen.CollectorFile)
	await(t, "the collector to answer", func() bool { return c.send("/v1/logs", "{}") == http.StatusOK })
}

func (c *collector) kill() {
	if c.process != nil && c.process.ProcessState == nil {
		_ = c.process.Process.Kill()
		_ = c.process.Wait()
	}
}

func (c *collector) end(t *testing.T) {
	t.Helper()

	if err := c.process.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("ending the collector: %v", err)
	}

	if err := c.process.Wait(); err != nil {
		t.Fatalf("the collector ends with %v", err)
	}
}

func (c *collector) send(path, text string) int {
	client := http.Client{Timeout: 10 * time.Second}

	answer, err := client.Post("http://"+c.addr+path, "application/json", strings.NewReader(text))
	if err != nil {
		return 0
	}

	defer func() { _ = answer.Body.Close() }()

	return answer.StatusCode
}

func (c *collector) confirms(id string) bool {
	return c.send("/v1/logs", `{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"eventName":"audit","attributes":[{"key":"log.record.uid","value":{"stringValue":"`+id+`"}}]}]}]}]}`) == http.StatusOK
}

func (c *collector) saved(t *testing.T) map[string]int {
	t.Helper()

	files, err := filepath.Glob(filepath.Join(c.directory, "events", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	times := map[string]int{}

	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}

		for line := range strings.Lines(string(content)) {
			if !json.Valid([]byte(line)) {
				continue
			}

			for _, id := range idRe.FindAllString(line, -1) {
				times[id]++
			}
		}
	}

	return times
}

func await(t *testing.T, what string, isReached func() bool) {
	t.Helper()

	for end := time.Now().Add(longestWait); time.Now().Before(end); time.Sleep(oneLook) {
		if isReached() {
			return
		}
	}

	t.Fatalf("waiting for %s took longer than %s", what, longestWait)
}

func missing(confirmed []string, times map[string]int) []string {
	return slices.DeleteFunc(slices.Clone(confirmed), func(id string) bool { return times[id] > 0 })
}

func checkThatNothingIsMissing(t *testing.T, place string, confirmed []string, times map[string]int) {
	t.Helper()

	if lost := missing(confirmed, times); len(lost) > 0 {
		t.Errorf("%s lack %d of %d confirmed events, for example %s", place, len(lost), len(confirmed), lost[0])
	}
}

func TestTheRealCollectorStartsWithTheGeneratedSettingsAndTakesEverySignal(t *testing.T) {
	c := newCollector(t, newStore(t).URL)
	c.start(t)

	for _, path := range []string{"/v1/logs", "/v1/metrics", "/v1/traces"} {
		if status := c.send(path, "{}"); status != http.StatusOK {
			t.Errorf("%s gives the status %d", path, status)
		}
	}

	c.end(t)
}

func TestAStoreThatStaysAwayNeverStopsAConfirmationAndGetsEachEventLater(t *testing.T) {
	const calls = callsOfTheDefaultQueue + 200

	s := newStore(t)
	s.isAway.Store(true)

	c := newCollector(t, s.URL)
	c.start(t)

	confirmed := []string{}

	for number := range calls {
		id := fmt.Sprintf("event-%d-end", number)
		if !c.confirms(id) {
			t.Fatalf("the collector refuses call %d while the store is away", number+1)
		}

		confirmed = append(confirmed, id)
	}

	c.end(t)
	s.isAway.Store(false)
	c.start(t)

	await(t, "the store to get each event", func() bool { return len(missing(confirmed, s.received())) == 0 })
	checkThatNothingIsMissing(t, "the files", confirmed, c.saved(t))
}

func TestNoConfirmedEventGetsLostWhileTheCollectorDiesAndTheStoreGoesAway(t *testing.T) {
	const (
		writers      = 4
		fewestDeaths = 10
		shortestLife = 200 * time.Millisecond
		spreadOfLife = 800 * time.Millisecond
		pause        = 5 * time.Millisecond
	)

	s := newStore(t)
	c := newCollector(t, s.URL)

	var (
		number  atomic.Int64
		isOver  atomic.Bool
		all     sync.WaitGroup
		written [writers][]string
	)

	for writer := range writers {
		all.Go(func() {
			for !isOver.Load() {
				id := fmt.Sprintf("event-%d-end", number.Add(1))
				for !isOver.Load() {
					if c.confirms(id) {
						written[writer] = append(written[writer], id)

						break
					}

					time.Sleep(pause)
				}

				time.Sleep(pause)
			}
		})
	}

	deaths := 0
	for ; deaths < fewestDeaths || int(number.Load()) < *fewestEvents; deaths++ {
		c.start(t)
		s.isAway.Store(rand.N(2) == 0)
		time.Sleep(shortestLife + rand.N(spreadOfLife))
		c.kill()
	}

	c.start(t)
	s.isAway.Store(false)
	isOver.Store(true)
	all.Wait()

	confirmed := slices.Concat(written[:]...)
	t.Logf("the collector died %d times during %d confirmed events", deaths, len(confirmed))

	await(t, "the store to get each event", func() bool { return len(missing(confirmed, s.received())) == 0 })
	checkThatNothingIsMissing(t, "the files", confirmed, c.saved(t))
}

func TestTheRefillSendsEachEventOfTheFilesToTheStore(t *testing.T) {
	const calls = 50

	s := newStore(t)
	c := newCollector(t, s.URL)
	c.start(t)

	confirmed := []string{}

	for number := range calls {
		id := fmt.Sprintf("event-%d-end", number)
		if !c.confirms(id) {
			t.Fatalf("the collector refuses call %d", number+1)
		}

		confirmed = append(confirmed, id)
	}

	long := "event-" + fmt.Sprint(calls) + "-end"
	if text := `{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"body":{"stringValue":"` + strings.Repeat("a", 3<<20) + long + `"}}]}]}]}`; c.send("/v1/logs", text) != http.StatusOK {
		t.Fatal("the collector refuses a long event")
	}

	confirmed = append(confirmed, long)
	c.end(t)

	s.lock.Lock()
	clear(s.times)
	s.lock.Unlock()

	c.run(t, collectorgen.RefillFile, "EVENT_FILES="+filepath.Join(c.directory, "events", "*.jsonl"))
	await(t, "the store to get each event again", func() bool { return len(missing(confirmed, s.received())) == 0 })
	c.end(t)
}

func callOf(id string) string {
	return `{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"body":{"stringValue":"{\"resourceLogs\":[]}"},"attributes":[{"key":"log.record.uid","value":{"stringValue":"` + id + `"}}]}]}]}]}`
}

func TestTheRefillLosesACallBehindAHalfCallUntilTheCommandOfTheGuideSeparatesThem(t *testing.T) {
	const (
		first  = "event-1-end"
		half   = "event-2-end"
		joined = "event-3-end"
		last   = "event-4-end"
	)

	command := regexp.MustCompile(`(?m)^sed .*$`).FindString(programtest.Read(t, "../../cmd/collector-gen", "docs/usage.md"))
	if command == "" {
		t.Fatal("the guide names no command that separates two calls")
	}

	s := newStore(t)
	c := newCollector(t, s.URL)
	events := t.TempDir()

	programtest.Write(t, events, "events.jsonl", callOf(first)+"\n"+callOf(half)[:60]+callOf(joined)+"\n"+callOf(last)+"\n")

	for _, test := range []struct {
		file string
		want []string
	}{
		{"events.jsonl", []string{first, last}},
		{"repaired.jsonl", []string{first, last, joined}},
	} {
		c.run(t, collectorgen.RefillFile, "EVENT_FILES="+filepath.Join(events, test.file))
		await(t, "the store to get the events of "+test.file, func() bool { return len(missing(test.want, s.received())) == 0 })
		c.end(t)

		if got := len(s.received()); got != len(test.want) {
			t.Errorf("the store holds %d events after %s, want %d", got, test.file, len(test.want))
		}

		repair := exec.Command("sh", "-c", command)
		repair.Dir = events

		if out, err := repair.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", command, err, out)
		}
	}
}
