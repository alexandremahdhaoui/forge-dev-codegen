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
	"net"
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

	directoryOfTheGuide    = "/var/lib/observability"
	addressOfTheOwnMetrics = "127.0.0.1:8888"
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
	calls  map[string]string
}

func newStore(t *testing.T) *store {
	t.Helper()

	s := &store{times: map[string]int{}, calls: map[string]string{}}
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
			s.calls[id] = string(content)
		}
	}))
	t.Cleanup(s.Close)

	return s
}

func (s *store) forget() (calls map[string]string) {
	s.lock.Lock()
	defer s.lock.Unlock()

	calls = s.calls
	s.times, s.calls = map[string]int{}, map[string]string{}

	return calls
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

func (c *collector) run(t *testing.T, file string, arguments ...string) {
	t.Helper()

	c.process = exec.Command(collectortest.Program(t), append([]string{"--config=" + filepath.Join(c.settings, file)}, arguments...)...)
	c.process.Stdout, c.process.Stderr = c.log, c.log

	if err := c.process.Start(); err != nil {
		t.Fatalf("starting the collector: %v", err)
	}
}

func (c *collector) start(t *testing.T, arguments ...string) {
	t.Helper()

	c.run(t, collectorgen.CollectorFile, append(arguments, "--set=service.telemetry.metrics.level=none")...)
	await(t, "the collector to answer", func() bool { return c.send("/v1/logs", "{}") == http.StatusOK })
}

func (c *collector) refillBesideAnotherCollector(t *testing.T, files string) {
	t.Helper()

	if other, err := net.Listen("tcp", addressOfTheOwnMetrics); err == nil {
		t.Cleanup(func() { _ = other.Close() })
	}

	t.Setenv("EVENT_FILES", files)
	c.run(t, collectorgen.RefillFile)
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

	long := fmt.Sprintf("event-%d-end", calls)
	if c.send("/v1/logs", longCallOf(long, 3<<20)) != http.StatusOK {
		t.Fatal("the collector refuses a long event")
	}

	confirmed = append(confirmed, long)

	await(t, "the store to get each event", func() bool { return len(missing(confirmed, s.received())) == 0 })
	c.end(t)

	first := s.forget()

	c.refillBesideAnotherCollector(t, filepath.Join(c.directory, "events", "*.jsonl"))
	await(t, "the store to get each event again", func() bool { return len(missing(confirmed, s.received())) == 0 })
	c.end(t)

	again := s.forget()

	for _, id := range confirmed {
		if again[id] != first[id] {
			t.Fatalf("the refill changes the event %s\nfirst\n%.1000q\nagain\n%.1000q", id, first[id], again[id])
		}
	}
}

func TestOnlyTheUserOfTheCollectorReadsTheEvents(t *testing.T) {
	c := newCollector(t, newStore(t).URL)
	c.start(t)

	if !c.confirms("event-1-end") {
		t.Fatal("the collector refuses an event")
	}

	c.end(t)

	for _, directory := range []string{"events", "queue"} {
		about, err := os.Stat(filepath.Join(c.directory, directory))
		if err != nil {
			t.Fatal(err)
		}

		if mode := about.Mode().Perm(); mode != 0o700 {
			t.Errorf("the directory %s has the mode %o, want 700", directory, mode)
		}
	}
}

func sizeOfTheQueue(t *testing.T, c *collector) int64 {
	t.Helper()

	size := int64(0)

	files, err := os.ReadDir(filepath.Join(c.directory, "queue"))
	if err != nil {
		t.Fatal(err)
	}

	for _, file := range files {
		about, err := file.Info()
		if err != nil {
			t.Fatal(err)
		}

		size += about.Size()
	}

	return size
}

func TestTheCommandOfTheGuideMakesTheQueueSmallAndKeepsTheWaitingEvents(t *testing.T) {
	const (
		calls = 200
		late  = "event-200-end"
	)

	settings := regexp.MustCompile(`--set=extensions\.file_storage\.compaction\.\S+`).FindAllString(guide(t), -1)
	if len(settings) == 0 {
		t.Fatal("the guide names no command that makes the queue small")
	}

	s := newStore(t)
	s.isAway.Store(true)

	c := newCollector(t, s.URL)
	c.start(t)

	sent := []string{}

	for number := range calls {
		id := fmt.Sprintf("event-%d-end", number)
		if c.send("/v1/logs", longCallOf(id, 20<<10)) != http.StatusOK {
			t.Fatalf("the collector refuses call %d", number+1)
		}

		sent = append(sent, id)
	}

	c.end(t)
	s.isAway.Store(false)
	c.start(t)
	await(t, "the store to get each event", func() bool { return len(missing(sent, s.received())) == 0 })
	c.end(t)

	s.isAway.Store(true)
	c.start(t)

	if !c.confirms(late) {
		t.Fatal("the collector refuses the late event")
	}

	c.end(t)

	before := sizeOfTheQueue(t, c)

	for i := range settings {
		settings[i] = strings.Replace(settings[i], directoryOfTheGuide, c.directory, 1)
	}

	c.start(t, settings...)

	if after := sizeOfTheQueue(t, c); after*4 > before {
		t.Errorf("the queue has %d bytes before the command and %d after it", before, after)
	}

	s.isAway.Store(false)
	c.end(t)
	c.start(t)
	await(t, "the store to get the event that waited", func() bool { return len(missing([]string{late}, s.received())) == 0 })
}

func guide(t *testing.T) string {
	t.Helper()

	return programtest.Read(t, "../../cmd/collector-gen", "docs/usage.md")
}

func longCallOf(id string, size int) string {
	return `{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"body":{"stringValue":"` + strings.Repeat("a", size) + id + `"}}]}]}]}`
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

	command := regexp.MustCompile(`(?m)^umask .*\n(?:.*\n)*?.*> repaired\.jsonl$`).FindString(guide(t))
	if command == "" {
		t.Fatal("the guide names no command that separates two calls")
	}

	s := newStore(t)
	c := newCollector(t, s.URL)
	place := t.TempDir()

	programtest.Write(t, c.directory, "events/events-2026-12-31T10-00-00.000-size.jsonl", callOf(first)+"\n"+callOf(half)[:60]+callOf(joined)+"\n")
	programtest.Write(t, c.directory, "events/events.jsonl", callOf(last)+"\n")

	repair := exec.Command("sh", "-c", strings.ReplaceAll(command, directoryOfTheGuide, c.directory))
	repair.Dir = place

	if out, err := repair.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", command, err, out)
	}

	about, err := os.Stat(filepath.Join(place, "repaired.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	if mode := about.Mode().Perm(); mode != 0o600 {
		t.Errorf("the repaired file has the mode %o, want 600", mode)
	}

	for _, test := range []struct {
		files string
		want  []string
	}{
		{filepath.Join(c.directory, "events", "*.jsonl"), []string{first, last}},
		{filepath.Join(place, "repaired.jsonl"), []string{joined}},
	} {
		c.refillBesideAnotherCollector(t, test.files)
		await(t, "the store to get the events of "+test.files, func() bool { return len(missing(test.want, s.received())) == 0 })
		c.end(t)

		if got := slices.Sorted(maps.Keys(s.forget())); !slices.Equal(got, test.want) {
			t.Errorf("%s gives the store the events %v, want %v", test.files, got, test.want)
		}
	}
}
