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

package observability_test

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	pathOfMetrics = "/v1/metrics"
	pathOfSpans   = "/v1/traces"
	longLimit     = "5000"
	shortLimit    = "400"
)

type collector struct {
	*httptest.Server
	lock  sync.Mutex
	calls map[string][][]byte
	waits map[string]time.Duration
}

func newCollector(t *testing.T, answer func(call int, writer http.ResponseWriter, request *http.Request)) *collector {
	t.Helper()

	c := &collector{calls: map[string][][]byte{}, waits: map[string]time.Duration{}}
	c.Server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("reading a call: %v", err)
		}

		form := "application/x-protobuf"
		if request.URL.Path == pathOfEvents {
			form = "application/json"
		}

		if kind := request.Header.Get("Content-Type"); request.Method != http.MethodPost || kind != form {
			t.Errorf("the collector received %s %s with the content type %q", request.Method, request.URL.Path, kind)
		}

		for _, name := range []string{"Authorization", "Content-Encoding"} {
			if value := request.Header.Get(name); value != "" {
				t.Errorf("the collector received the header %s with %q", name, value)
			}
		}

		c.lock.Lock()
		c.calls[request.URL.Path] = append(c.calls[request.URL.Path], body)
		call := len(c.calls[request.URL.Path])
		c.lock.Unlock()

		writer.Header().Set("Content-Type", form)

		started := time.Now()
		answer(call, writer, request)

		c.lock.Lock()
		c.waits[request.URL.Path] += time.Since(started)
		c.lock.Unlock()
	}))
	t.Cleanup(c.Close)

	return c
}

func (c *collector) received(path string) [][]byte {
	c.lock.Lock()
	defer c.lock.Unlock()

	return c.calls[path]
}

func success(int, http.ResponseWriter, *http.Request) {}

func status(code int) func(int, http.ResponseWriter, *http.Request) {
	return func(_ int, writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(code) }
}

func printed(t *testing.T, binary, name, url, timeLimit string) string {
	t.Helper()

	out, err := exec.Command(binary, name, url, timeLimit).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, out)
	}

	return string(out)
}

func holds(t *testing.T, text string, parts ...string) {
	t.Helper()

	for _, part := range parts {
		if !strings.Contains(strings.ToLower(text), strings.ToLower(part)) {
			t.Errorf("the program printed\n%s\nwithout %q", text, part)
		}
	}
}

func fieldsOf(t *testing.T, message []byte, path ...protowire.Number) [][]byte {
	t.Helper()

	if len(path) == 0 {
		return [][]byte{message}
	}

	var found [][]byte

	for len(message) > 0 {
		number, kind, length := protowire.ConsumeTag(message)
		if length < 0 {
			t.Fatalf("a call holds no protobuf: %v", protowire.ParseError(length))
		}

		message = message[length:]

		size := protowire.ConsumeFieldValue(number, kind, message)
		if size < 0 {
			t.Fatalf("a call holds no protobuf: %v", protowire.ParseError(size))
		}

		value := message[:size]
		if kind == protowire.BytesType {
			value, _ = protowire.ConsumeBytes(value)
		}

		if number == path[0] {
			found = append(found, fieldsOf(t, value, path[1:]...)...)
		}

		message = message[size:]
	}

	return found
}

func fieldOf(t *testing.T, message []byte, path ...protowire.Number) []byte {
	t.Helper()

	return bytes.Join(fieldsOf(t, message, path...), nil)
}

func attributesOf(t *testing.T, message []byte, field protowire.Number) map[string]any {
	t.Helper()

	attributes := map[string]any{}

	for _, pair := range fieldsOf(t, message, field) {
		name := string(fieldOf(t, pair, 1))
		attributes[name] = string(fieldOf(t, pair, 2, 1))

		if number := fieldOf(t, pair, 2, 3); len(number) > 0 {
			value, _ := protowire.ConsumeVarint(number)
			attributes[name] = float64(value)
		}
	}

	return attributes
}

func resourceIsTheProgram(t *testing.T, call []byte) {
	t.Helper()

	want := map[string]any{"service.name": "memo", "service.version": "1.4.0"}
	if got := attributesOf(t, fieldOf(t, call, 1, 1), 1); !reflect.DeepEqual(got, want) {
		t.Errorf("a call has the resource %v and not %v", got, want)
	}

	if scope := string(fieldOf(t, call, 1, 2, 1, 1)); scope != "memo" {
		t.Errorf("a call has the scope %q", scope)
	}
}

func theSpansReachTheCollector(t *testing.T, program string) {
	to := newCollector(t, success)

	if out := printed(t, program, "requests", to.URL, longLimit); out != "" {
		t.Errorf("the program printed\n%s", out)
	}

	calls := to.received(pathOfSpans)
	if len(calls) != 1 {
		t.Fatalf("the spans needed %d calls", len(calls))
	}

	resourceIsTheProgram(t, calls[0])

	spans := fieldsOf(t, calls[0], 1, 2, 2)
	if len(spans) != len(requestsOfTheProgram) {
		t.Fatalf("the collector has %d spans", len(spans))
	}

	for i, want := range requestsOfTheProgram {
		span := spans[i]

		got := map[string]any{
			"name":   string(fieldOf(t, span, 5)),
			"trace":  hex.EncodeToString(fieldOf(t, span, 1)),
			"span":   hex.EncodeToString(fieldOf(t, span, 2)),
			"parent": hex.EncodeToString(fieldOf(t, span, 4)),
			"server": fieldOf(t, span, 6)[0],
			"start":  binary.LittleEndian.Uint64(fieldOf(t, span, 7)),
			"end":    binary.LittleEndian.Uint64(fieldOf(t, span, 8)),
			"error":  bytes.Equal(fieldOf(t, span, 15, 3), []byte{2}),
		}
		wanted := map[string]any{
			"name":   want.span,
			"trace":  "4bf92f3577b34da6a3ce929d0e0e4736",
			"span":   "00f067aa0ba902b7",
			"parent": "b7ad6b7169203331",
			"server": byte(2),
			"start":  uint64(1766685600123000000),
			"end":    uint64(1766685600171000000),
			"error":  want.attributes["error.type"] != nil,
		}

		if !reflect.DeepEqual(got, wanted) {
			t.Errorf("request %d has the span\n%v\nand not\n%v", i, got, wanted)
		}

		if attributes := attributesOf(t, span, 9); !reflect.DeepEqual(attributes, want.attributes) {
			t.Errorf("request %d has the attributes\n%v\nand not\n%v", i, attributes, want.attributes)
		}
	}
}

func theMetricsReachTheCollector(t *testing.T, program string) {
	to := newCollector(t, success)
	printed(t, program, "requests", to.URL, longLimit)

	calls := to.received(pathOfMetrics)
	if len(calls) == 0 {
		t.Fatal("the collector has no metrics")
	}

	last := calls[len(calls)-1]
	resourceIsTheProgram(t, last)

	metrics := fieldsOf(t, last, 1, 2, 2)
	if len(metrics) != 1 {
		t.Fatalf("the collector has %d metrics", len(metrics))
	}

	if name, unit := string(fieldOf(t, metrics[0], 1)), string(fieldOf(t, metrics[0], 3)); name != "http.server.request.duration" || unit != "s" {
		t.Errorf("the metric has the name %q and the unit %q", name, unit)
	}

	if sums := fieldOf(t, metrics[0], 9, 2); !bytes.Equal(sums, []byte{2}) {
		t.Errorf("the metric has the temporality %v and not cumulative", sums)
	}

	points := fieldsOf(t, metrics[0], 9, 1)
	if len(points) != len(requestsOfTheProgram) {
		t.Fatalf("the metric has %d points", len(points))
	}

	for _, want := range requestsOfTheProgram {
		isFound := false

		for _, point := range points {
			if !reflect.DeepEqual(attributesOf(t, point, 9), want.attributes) {
				continue
			}

			isFound = true
			count := binary.LittleEndian.Uint64(fieldOf(t, point, 4))
			sum := math.Float64frombits(binary.LittleEndian.Uint64(fieldOf(t, point, 5)))

			if count != 1 || sum != 0.048 {
				t.Errorf("%q has the count %d and the sum %v", want.span, count, sum)
			}

			if first := math.Float64frombits(binary.LittleEndian.Uint64(fieldOf(t, point, 7))); first != 0.005 {
				t.Errorf("the first bucket ends at %v", first)
			}
		}

		if !isFound {
			t.Errorf("no point has the attributes %v", want.attributes)
		}
	}
}

func aCounterReachesTheCollector(t *testing.T, program string) {
	to := newCollector(t, success)
	printed(t, program, "values", to.URL, longLimit)

	calls := to.received(pathOfMetrics)
	last := calls[len(calls)-1]

	for _, metric := range fieldsOf(t, last, 1, 2, 2) {
		if string(fieldOf(t, metric, 1)) != "http.server.active_requests" {
			continue
		}

		if value := math.Float64frombits(binary.LittleEndian.Uint64(fieldOf(t, metric, 7, 1, 4))); value != -1 {
			t.Errorf("the counter has the value %v", value)
		}

		if rises := fieldOf(t, metric, 7, 3); len(rises) > 0 && rises[0] != 0 {
			t.Error("the counter can only rise")
		}

		return
	}

	t.Error("the collector has no counter")
}

func aCollectorThatRunsNowhereStopsNothing(t *testing.T, program string) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()

	holds(t, printed(t, program, "requests", gone.URL, longLimit),
		`losing spans, because sending 4 spans to "`+gone.URL+pathOfSpans+`" failed: "`,
		`losing the last metrics, because the program stops and sending them to "`+gone.URL+pathOfMetrics+`" failed: "`,
		"connection refused",
	)
}

func aStatusThatIsNoSuccessIsPrinted(t *testing.T, program string) {
	for _, code := range []int{http.StatusTemporaryRedirect, http.StatusBadRequest, http.StatusServiceUnavailable} {
		to := newCollector(t, status(code))

		holds(t, printed(t, program, "requests", to.URL, longLimit),
			`sending 4 spans to "`+to.URL+pathOfSpans+`" failed: "the collector answered with the status `+strconv.Itoa(code)+`"`,
			`sending them to "`+to.URL+pathOfMetrics+`" failed: "the collector answered with the status `+strconv.Itoa(code)+`"`,
		)

		if calls := len(to.received(pathOfSpans)); calls != 1 {
			t.Errorf("the status %d gave %d calls with spans", code, calls)
		}
	}
}

func newCollectorWithoutAnswers(t *testing.T) *collector {
	t.Helper()

	stop := make(chan struct{})
	to := newCollector(t, func(_ int, _ http.ResponseWriter, request *http.Request) {
		select {
		case <-stop:
		case <-request.Context().Done():
		}
	})

	t.Cleanup(func() { close(stop) })

	return to
}

func theStopWaitsAtMostFiveSecondsForTheMetrics(t *testing.T, program string) {
	to := newCollectorWithoutAnswers(t)
	out := printed(t, program, "requests", to.URL, "6000")
	to.Close()

	if spans, metrics := to.waits[pathOfSpans], to.waits[pathOfMetrics]; 2*spans > metrics {
		t.Errorf("the call for the spans waited %s after the %s of the metrics, and only the rest of the timeLimit is left for the spans", spans, metrics)
	}

	want := `losing the last metrics, because the program stops and sending them to "` + to.URL + pathOfMetrics + `" failed: "a program that stops waits at most 5s for its last metrics"`
	if count := strings.Count(out, "losing the last metrics"); count != 1 || !strings.Contains(out, want) {
		t.Errorf("the program printed\n%s\nand not once\n%s", out, want)
	}

	holds(t, out, "4 spans", "no answer came within the timeLimit of 6s")
}

func aRunningCallNeverMakesTheStopLonger(t *testing.T, program string) {
	to := newCollectorWithoutAnswers(t)
	out := printed(t, program, "requests and a pause", to.URL, "3000")

	if count := strings.Count(out, "losing the last metrics"); count != 1 {
		t.Errorf("the program printed %d times that the last metrics are lost\n%s", count, out)
	}
}

func onlyTheLastCallLosesMetrics(t *testing.T, program string) {
	to := newCollector(t, func(call int, writer http.ResponseWriter, request *http.Request) {
		if call == 1 && request.URL.Path == pathOfMetrics {
			time.Sleep(2 * time.Second)
			writer.WriteHeader(http.StatusServiceUnavailable)
		}
	})

	if out := printed(t, program, "requests and a pause", to.URL, longLimit); out != "" {
		t.Errorf("the last call held all sums, and the program printed\n%s", out)
	}

	calls := to.received(pathOfMetrics)
	if points := len(fieldsOf(t, calls[len(calls)-1], 1, 2, 2, 9, 1)); len(calls) != 2 || points != len(requestsOfTheProgram) {
		t.Errorf("the metrics needed %d calls, and the last one holds %d points", len(calls), points)
	}
}

func dataAfterTheStopIsCounted(t *testing.T, program string) {
	to := newCollector(t, success)
	want := ""

	for i, request := range requestsOfTheProgram {
		for j, lost := range []string{`a value of the metric "http.server.request.duration"`, `the span "` + request.span + `"`} {
			want += "losing " + lost + ", because it came after the stop of the program began. Lost for this reason so far: " + strconv.Itoa(2*i+j+1) + "\n"
		}
	}

	if out := printed(t, program, "requests after the stop", to.URL, longLimit); out != want {
		t.Errorf("the program printed\n%s\nand not\n%s", out, want)
	}

	calls := to.received(pathOfSpans)
	if len(calls) != 1 || len(fieldsOf(t, calls[0], 1, 2, 2)) != len(requestsOfTheProgram) {
		t.Errorf("the spans in front of the stop needed %d calls", len(calls))
	}
}

func theVariablesOfTheLibraryChangeNothing(t *testing.T, program string) {
	other := newCollector(t, success)

	withTLS := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(withTLS.Close)

	certificate := filepath.Join(t.TempDir(), "ca.pem")
	write(t, filepath.Dir(certificate), "ca.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: withTLS.Certificate().Raw})))

	variables := map[string]string{
		"ALL_PROXY":                      other.URL,
		"HTTP_PROXY":                     other.URL,
		"http_proxy":                     other.URL,
		"OTEL_BSP_EXPORT_TIMEOUT":        "1",
		"OTEL_BSP_MAX_EXPORT_BATCH_SIZE": "1",
		"OTEL_BSP_MAX_QUEUE_SIZE":        "1",
		"OTEL_BSP_SCHEDULE_DELAY":        "1",
		"OTEL_EXPORTER_OTLP_CERTIFICATE": certificate,
		"OTEL_EXPORTER_OTLP_COMPRESSION": "gzip",
		"OTEL_EXPORTER_OTLP_ENDPOINT":    other.URL,
		"OTEL_EXPORTER_OTLP_HEADERS":     "authorization=word",
		"OTEL_EXPORTER_OTLP_INSECURE":    "false",

		"OTEL_EXPORTER_OTLP_METRICS_DEFAULT_HISTOGRAM_AGGREGATION": "base2_exponential_bucket_histogram",

		"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT":               other.URL,
		"OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE": "delta",
		"OTEL_EXPORTER_OTLP_PROTOCOL":                       "http/json",
		"OTEL_EXPORTER_OTLP_TIMEOUT":                        "1",
		"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT":                other.URL,
		"OTEL_METRICS_EXEMPLAR_FILTER":                      "always_on",
		"OTEL_METRIC_EXPORT_INTERVAL":                       "1",
		"OTEL_METRIC_EXPORT_MAX_BATCH_SIZE":                 "1",
		"OTEL_METRIC_EXPORT_TIMEOUT":                        "1",
		"OTEL_RESOURCE_ATTRIBUTES":                          "deployment.environment.name=other",
		"OTEL_SDK_DISABLED":                                 "true",
		"OTEL_SERVICE_NAME":                                 "other",
		"OTEL_SPAN_ATTRIBUTE_COUNT_LIMIT":                   "1",
		"OTEL_TRACES_SAMPLER":                               "always_off",
	}

	script := "#!/bin/sh\n"
	for name, value := range variables {
		script += "export " + name + "='" + value + "'\n"
	}

	withVariables := filepath.Join(t.TempDir(), "with-variables")
	if err := os.WriteFile(withVariables, []byte(script+"exec '"+program+"' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	theSpansReachTheCollector(t, withVariables)
	theMetricsReachTheCollector(t, withVariables)
	aCounterReachesTheCollector(t, withVariables)
	theNextCallSendsTheSumsAgain(t, withVariables)
	everyLostSpanIsCounted(t, withVariables)
	holds(t, printed(t, withVariables, "requests", "http://collector.invalid", longLimit), "losing the last metrics", "losing")

	if calls := len(other.received(pathOfSpans)) + len(other.received(pathOfMetrics)) + len(other.received("/")); calls != 0 {
		t.Errorf("the collector of the variables received %d calls", calls)
	}
}

func everyLostSpanIsCounted(t *testing.T, program string) {
	to := newCollectorWithoutAnswers(t)

	out := printed(t, program, "flood", to.URL, shortLimit)

	sent := map[string]bool{}
	for _, spans := range to.received(pathOfSpans) {
		if sent[string(spans)] {
			t.Error("the program sent the same spans in two calls")
		}

		sent[string(spans)] = true
	}

	if len(sent) == 0 {
		t.Error("the program sent no spans")
	}

	lost := 0

	for _, line := range regexp.MustCompile(`(?m)^losing (?:spans, because sending )?(\d+) spans`).FindAllStringSubmatch(out, -1) {
		count, err := strconv.Atoi(line[1])
		if err != nil {
			t.Fatal(err)
		}

		lost += count
	}

	if lost != 3000 {
		t.Errorf("the lines count %d lost spans and not 3000\n%s", lost, out)
	}

	holds(t, out, `because 2048 spans already waited for "`+to.URL+pathOfSpans+`"`, "no answer came within the timeLimit of 400ms")
}

func aPartThatTheCollectorRefusesIsPrinted(t *testing.T, program string) {
	part := protowire.AppendVarint(protowire.AppendTag(nil, 1, protowire.VarintType), 2)
	part = protowire.AppendString(protowire.AppendTag(part, 2, protowire.BytesType), "too\nold")
	refusal := protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), part)

	for name, one := range map[string]struct {
		answer []byte
		want   []string
	}{
		"a refused part": {refusal, []string{`OTLP partial success: too\nold (2 spans rejected)"`, `OTLP partial success: too\nold (2 metric data points rejected)"`}},
		"no part":        {[]byte{0x0a, 0x00}, nil},
	} {
		to := newCollector(t, func(_ int, writer http.ResponseWriter, _ *http.Request) { _, _ = writer.Write(one.answer) })
		out := printed(t, program, "requests", to.URL, longLimit)

		holds(t, out, one.want...)

		if one.want == nil && out != "" {
			t.Errorf("%s printed\n%s", name, out)
		}
	}
}

func theNextCallSendsTheSumsAgain(t *testing.T, program string) {
	to := newCollector(t, func(call int, writer http.ResponseWriter, request *http.Request) {
		if call == 1 && request.URL.Path == pathOfMetrics {
			writer.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	out := printed(t, program, "requests and a pause", to.URL, longLimit)

	if want := `sending the metrics to "` + to.URL + pathOfMetrics + `": "the collector answered with the status 503". The next call sends their sums again` + "\n"; out != want {
		t.Errorf("the program printed\n%s\nand not\n%s", out, want)
	}

	calls := to.received(pathOfMetrics)
	if len(calls) < 2 {
		t.Fatalf("the metrics needed %d calls", len(calls))
	}

	if points := len(fieldsOf(t, calls[len(calls)-1], 1, 2, 2, 9, 1)); points != len(requestsOfTheProgram) {
		t.Errorf("the last call holds %d points", points)
	}
}

func lostAttributesArePrinted(t *testing.T, program string) {
	to := newCollector(t, success)

	holds(t, printed(t, program, "combinations", to.URL, longLimit),
		`losing attributes of the metric "http.server.request.duration", because it has too many different attributes`)
}

func aWrongIDIsRefused(t *testing.T, program string) {
	to := newCollector(t, success)

	for name, want := range map[string]string{
		"wrong trace id": `the trace id "4BF92F3577B34DA6A3CE929D0E0E4736" of the span "checkOut" is not valid`,
		"wrong span id":  `the span id "0000000000000000" of the span "checkOut" is not valid`,
		"wrong parent":   `the parent span id "b7ad" of the span "checkOut" is not valid`,
		"infinite":       `the value of "http.server.request.duration" is not a finite number`,
	} {
		failsAt(t, program, name, to.URL, longLimit, want)
	}
}

func aWrongSettingIsRefused(t *testing.T, program string) {
	const wrongURL = "the url of the collector is not valid, write a url such as http://collector:4318 without a user, a password and a query"

	for _, url := range []string{"", "collector:4318", "ftp://collector", "http://", "http://user:word@collector", "http://collector?a=b", "http://collector#a"} {
		failsAt(t, program, "requests", url, longLimit, wrongURL)
	}

	failsAt(t, program, "requests", "http://collector", "0", "the time limit of the collector is not above 0")
}

func onlyTheTimeLimitEndsACall(t *testing.T, program string) {
	const longerThanEachHiddenLimit = 10 * time.Minute

	silent := programtest.SilentServer(t)
	command := exec.Command(program, "requests", "http://"+silent, strconv.FormatInt(longerThanEachHiddenLimit.Milliseconds(), 10))

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = command.Process.Kill()
		_ = command.Wait()
	}()

	if limit := programtest.LimitOfTheConnection(t, command.Process.Pid, silent); limit != programtest.NoLimit && limit < longerThanEachHiddenLimit {
		t.Errorf("the connection ends after %s with a timeLimit of %s", limit, longerThanEachHiddenLimit)
	}
}

func checksOfTheCollector() map[string]func(*testing.T, string) {
	return map[string]func(*testing.T, string){
		"only the time limit ends a call":            onlyTheTimeLimitEndsACall,
		"the spans reach the collector":              theSpansReachTheCollector,
		"the metrics reach the collector":            theMetricsReachTheCollector,
		"a counter reaches the collector":            aCounterReachesTheCollector,
		"a collector that is gone stops nothing":     aCollectorThatRunsNowhereStopsNothing,
		"a status that is no success is printed":     aStatusThatIsNoSuccessIsPrinted,
		"every lost span is counted":                 everyLostSpanIsCounted,
		"the stop waits at most 5s for the metrics":  theStopWaitsAtMostFiveSecondsForTheMetrics,
		"a running call makes no stop longer":        aRunningCallNeverMakesTheStopLonger,
		"only the last call loses metrics":           onlyTheLastCallLosesMetrics,
		"data after the stop is counted":             dataAfterTheStopIsCounted,
		"variables of the library change nothing":    theVariablesOfTheLibraryChangeNothing,
		"a part that the collector refuses is shown": aPartThatTheCollectorRefusesIsPrinted,
		"the next call sends the sums again":         theNextCallSendsTheSumsAgain,
		"lost attributes are printed":                lostAttributesArePrinted,
		"a wrong id is refused":                      aWrongIDIsRefused,
		"a wrong setting is refused":                 aWrongSettingIsRefused,
	}
}
