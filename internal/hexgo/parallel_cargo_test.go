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

package hexgo_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	inn      = "testdata/inn"
	doorCode = "INN_DOOR_SYSTEM_CODE=code-of-the-door"
	fiftyOne = 51
)

type outcome struct {
	Failure string `json:"failure"`
	Guest   string `json:"guest"`
	Room    string `json:"room"`
}

func outcomesIn(t *testing.T, text string) []outcome {
	t.Helper()

	var read struct {
		Outcomes []outcome `json:"outcomes"`
	}
	if err := json.Unmarshal([]byte(text), &read); err != nil {
		t.Fatalf("reading %q: %v", text, err)
	}

	return read.Outcomes
}

func guestsNamed(count int) []string {
	names := []string{}
	for number := range count {
		names = append(names, fmt.Sprintf("guest-%d", number))
	}

	return names
}

func checkThatEachRoomHasOneGuest(t *testing.T, outcomes []outcome, names []string, rooms int) {
	t.Helper()

	guests, taken := []string{}, map[string]string{}

	for _, o := range outcomes {
		guests = append(guests, o.Guest)

		switch {
		case o.Failure == "innIsFull" && o.Room == "":
		case o.Failure != "" || o.Room == "":
			t.Errorf("the guest %s gets %+v", o.Guest, o)
		case taken[o.Room] != "":
			t.Errorf("%s and %s both get the room %s", taken[o.Room], o.Guest, o.Room)
		default:
			taken[o.Room] = o.Guest
		}
	}

	if !slices.Equal(guests, names) {
		t.Errorf("the answers have the order %q, want %q", guests, names)
	}

	if len(taken) != min(rooms, len(names)) {
		t.Errorf("%d guests get one of %d rooms", len(taken), rooms)
	}
}

func buildTheInn(t *testing.T) bothPrograms {
	t.Helper()

	goRoot, rustRoot := goprogramtest.Copy(t, inn+"/go"), programtest.Copy(t, inn+"/rust")

	for _, root := range []string{goRoot, rustRoot} {
		for _, file := range []string{"api/bell.v1.yaml", "api/inn.v1.yaml", "controllers.yaml", "wiring.yaml"} {
			goprogramtest.Write(t, root, file, goprogramtest.Read(t, inn, file))
		}
	}

	commands := goprogramtest.Read(t, inn, "cli.yaml")
	goprogramtest.Write(t, goRoot, "internal/driver/clidriver/cli.yaml", commands)
	goprogramtest.Write(t, rustRoot, "src/driver/cli/cli.yaml", commands)

	both := buildBoth(t, "inn", goRoot, rustRoot)
	programtest.CheckLayers(t, rustRoot)
	programtest.MustCargo(t, rustRoot, filepath.Dir(filepath.Dir(both.inRust)), "clippy", "--all-targets", "--", "-D", "warnings")

	both.environment = []string{doorCode}

	return both
}

func TestGoAndRustCallAMethodForEachEntryAtTheSameTime(t *testing.T) {
	t.Parallel()

	both := buildTheInn(t)

	for language, program := range map[string]string{"Go": both.inGo, "Rust": both.inRust} {
		t.Run(language, func(t *testing.T) { checkTheInn(t, both, program) })
	}

	t.Run("both languages print the same answers and refusals", func(t *testing.T) {
		for _, words := range []string{
			"gather a b c d", "gather a b c d e", "gather", "simulate", "simulate a", "simulate a b --rooms=0", "simulate a --guests-threads-max-concurrent-calls=1",
		} {
			if got := both.check(t, strings.Fields(words)...); got.code != 0 || got.err != "" {
				t.Errorf("%s gives %+v", words, got)
			}
		}

		unreadable := filepath.Join(t.TempDir(), "code-of-the-door")
		goprogramtest.Write(t, unreadable, "1/file", "")

		if got := both.check(t, "simulate", "a", "--rooms=1", "--inn-dir="+unreadable); got.code != 1 || !strings.Contains(got.err, "hidden/1") || strings.Contains(got.err, "code-of-the-door") {
			t.Errorf("the error of a called method gives %+v", got)
		}

		for _, number := range []string{"0", "-1", "4294967296"} {
			want := "reading the parameter guests_threads_max_concurrent_calls: the number is not from 1 to 4294967295"
			if got := both.check(t, "simulate", "a", "--guests-threads-max-concurrent-calls="+number); got.code != 1 || !strings.Contains(got.err, want) {
				t.Errorf("the limit %s gives %+v", number, got)
			}
		}
	})
}

func checkTheInn(t *testing.T, both bothPrograms, program string) {
	t.Helper()

	run := func(t *testing.T, words ...string) answer {
		t.Helper()

		got := both.run(t, program, words)
		if got.code != 0 {
			t.Fatalf("%.60q gives %+v", words, got)
		}

		return got
	}

	t.Run("two guests who want the last room never both get it", func(t *testing.T) {
		for range 20 {
			names := []string{"ada", "bob"}
			checkThatEachRoomHasOneGuest(t, outcomesIn(t, run(t, "simulate", "ada", "bob", "--rooms=1").out), names, 1)
		}
	})

	t.Run("more guests than rooms and more guests than calls at the same time", func(t *testing.T) {
		for _, database := range [][]string{nil, {"--inn-storage=sqlite", "--inn-storage-sqlite-path=" + filepath.Join(t.TempDir(), "inn.db")}} {
			names := guestsNamed(fiftyOne)
			words := slices.Concat([]string{"simulate", "--rooms=10"}, database, names)
			checkThatEachRoomHasOneGuest(t, outcomesIn(t, run(t, words...).out), names, 10)
		}
	})

	t.Run("the calls run at the same time up to the limit", func(t *testing.T) {
		names := guestsNamed(4)
		for i, o := range outcomesIn(t, run(t, append([]string{"gather"}, names...)...).out) {
			if o != (outcome{Guest: names[i], Room: "door"}) {
				t.Errorf("four guests meet with the limit 4, and one gets %+v", o)
			}
		}
	})

	t.Run("the limit holds back the fifth call", func(t *testing.T) {
		names := guestsNamed(5)
		for i, o := range outcomesIn(t, run(t, append([]string{"gather"}, names...)...).out) {
			if o != (outcome{Guest: names[i], Failure: "internalServerError"}) {
				t.Errorf("five guests never meet with the limit 4, and one gets %+v", o)
			}
		}

		for i, o := range outcomesIn(t, run(t, append([]string{"gather", "--meetings-threads-max-concurrent-calls=5"}, names...)...).out) {
			if o != (outcome{Guest: names[i], Room: "door"}) {
				t.Errorf("five guests meet with the limit 5, and one gets %+v", o)
			}
		}
	})

	t.Run("a crash is an error of one entry, undoes its rows and keeps the others", func(t *testing.T) {
		for limit, rooms := range map[string]string{"1": "2", "50": "4"} {
			got := run(t, "simulate", "crash", "ada", "crash", "bob", "--rooms="+rooms, "--guests-threads-max-concurrent-calls="+limit)
			outcomes := outcomesIn(t, got.out)
			checkThatEachRoomHasOneGuest(t, []outcome{outcomes[1], outcomes[3]}, []string{"ada", "bob"}, 2)

			for _, o := range []outcome{outcomes[0], outcomes[2]} {
				if o != (outcome{Guest: "crash", Failure: "internalServerError"}) {
					t.Errorf("the guest that crashes gets %+v", o)
				}
			}

			if strings.Count(got.err, "the guest falls down the stairs") != 2 || !strings.Contains(got.err, "controller/guest") {
				t.Errorf("the error output does not name both crashes and their place\n%s", got.err)
			}
		}
	})

	t.Run("a called controller reads its own settings and files", func(t *testing.T) {
		if got, want := outcomesIn(t, run(t, "gather", "ada", "--door-name=gate").out), (outcome{Guest: "ada", Room: "gate"}); !slices.Equal(got, []outcome{want}) {
			t.Errorf("the guest meets at %+v, want %+v", got, want)
		}

		closed := t.TempDir()
		goprogramtest.Write(t, closed, "2", "")

		names := []string{"ada", "bob", "eve"}
		outcomes := outcomesIn(t, run(t, "simulate", "ada", "bob", "eve", "--rooms=3", "--inn-dir="+closed).out)
		checkThatEachRoomHasOneGuest(t, outcomes, names, 2)

		if slices.ContainsFunc(outcomes, func(o outcome) bool { return o.Room == "2" }) {
			t.Errorf("a guest gets the closed room, %+v", outcomes)
		}
	})

	t.Run("each call gets the error that a test wishes for", func(t *testing.T) {
		wishing := both
		wishing.environment = []string{doorCode, "INN_INJECT_ERRORS=true", `FORGE_INJECTION={"id":"inn.1","rules":[{"port":"Door.pause","error":"failure","when":"beforeCall","calls":"every"}]}`}

		got := wishing.run(t, program, []string{"simulate", "ada", "bob", "--rooms=2"})
		if want := []outcome{{Guest: "ada", Failure: "internalServerError"}, {Guest: "bob", Failure: "internalServerError"}}; got.code != 0 || !slices.Equal(outcomesIn(t, got.out), want) {
			t.Errorf("a wish for the port Door gives %+v", got)
		}
	})

	t.Run("a server calls in parallel too", func(t *testing.T) { checkTheServer(t, program) })
}

func checkTheServer(t *testing.T, program string) {
	t.Helper()

	rings := make(chan string, 3*fiftyOne)

	bells := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rings <- r.Header.Get("Traceparent")

		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(bells.Close)

	server := exec.Command(program, "serve", "--rest-addr=127.0.0.1:0", "--health-addr="+programtest.FreeAddress(t), "--bell-client-base-url="+bells.URL)
	server.Dir = t.TempDir()
	server.Env = []string{"HOME=" + server.Dir, doorCode}

	stdout, err := server.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := server.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = server.Process.Kill()
		_ = server.Wait()
	})

	line, err := bufio.NewReader(stdout).ReadString('\n')
	port, isListening := strings.CutPrefix(strings.TrimSpace(line), "LISTENING ")

	if err != nil || !isListening {
		t.Fatalf("the server prints %q and the error %v", line, err)
	}

	post := func(path, body, traceParent string) string {
		t.Helper()

		request, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+port+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}

		request.Header.Set("Content-Type", "application/json")

		if traceParent != "" {
			request.Header.Set("Traceparent", traceParent)
		}

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}

		defer func() { _ = response.Body.Close() }()

		text, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode >= http.StatusMultipleChoices {
			t.Fatalf("%s gives %d, %s and the error %v", path, response.StatusCode, text, err)
		}

		return string(text)
	}

	names := guestsNamed(fiftyOne)

	body, err := json.Marshal(map[string]any{"names": names, "rooms": fiftyOne + 1})
	if err != nil {
		t.Fatal(err)
	}

	checkThatEachRoomHasOneGuest(t, outcomesIn(t, post("/parties", string(body), "")), names, fiftyOne+1)

	if got := post("/visits", `{"guest":"late","party":1}`, ""); !strings.Contains(got, `"guest":"late"`) {
		t.Errorf("the last room goes to %s", got)
	}

	const parent = "00f067aa0ba902b7"

	seen := map[string]bool{"": true}

	for _, sent := range []string{"4bf92f3577b34da6a3ce929d0e0e4736", "", "0af7651916cd43dd8448eb211c80319c"} {
		traceParent := ""
		if sent != "" {
			traceParent = "00-" + sent + "-" + parent + "-01"
		}

		post("/rings", `{"names":["ada","bob","eve"]}`, traceParent)

		first, second, third := <-rings, <-rings, <-rings
		if first != second || first != third {
			t.Errorf("the calls of one request carry the traces %q, %q and %q", first, second, third)
		}

		trace, span := "", ""
		if parts := strings.Split(first, "-"); len(parts) == 4 {
			trace, span = parts[1], parts[2]
		}

		if seen[trace] || seen[span] || span == parent || (sent != "" && trace != sent) {
			t.Errorf("a request with the trace %q gives the calls the header %q", sent, first)
		}

		seen[trace], seen[span] = true, true
	}
}
