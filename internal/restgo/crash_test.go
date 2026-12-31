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
	"iter"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const partToCrash = "PART_TO_CRASH"

type placeOfACrash struct{ file, call string }

var partsThatCrash = map[string]map[string]placeOfACrash{
	"Go": {
		"main":   {"cmd/players/zz_generated.main.go", "health.ReadyUntil(ctx)"},
		"driver": {"cmd/players/zz_generated.main.go", "ended <- start(ctx)"},
		"http":   {"internal/driver/restdriver/zz_generated.driver.go", "ended <- server.Serve("},
		"health": {"internal/driver/healthdriver/zz_generated.health.go", "_ = server.Serve("},
	},
	"Rust": {
		"main":   {"src/bin/zz_generated_players.rs", "health.ready_until("},
		"driver": {"src/bin/zz_generated_players.rs", "rest_driver.serve()"},
		"health": {"src/driver/health/mod.rs", "runtime.block_on(answer_each("},
	},
}

const (
	partAfterTheLimit  = "end after the limit"
	partInAHealthCheck = "health check"
)

var otherPartsThatCrash = map[string]map[string]placeOfACrash{
	"Go": {
		partInAHealthCheck: {"internal/driver/healthdriver/zz_generated.health.go", "status, text := http.StatusNotFound"},
	},
	"Rust": {
		partAfterTheLimit:  {"src/bin/zz_generated_players.rs", "close(&data_after_the_limit);"},
		partInAHealthCheck: {"src/driver/health/mod.rs", "let head = head_of(&mut connection)"},
	},
}

func aCrashInsideAHealthCheckEndsOnlyThisCheck(t *testing.T, p *program) {
	t.Helper()

	p.env = []string{partToCrash + "=" + partInAHealthCheck}
	p.start(t)
	p.env = nil

	const checks = 2

	for range checks {
		if answer, err := http.Get("http://" + p.health + "/healthz"); err == nil {
			_ = answer.Body.Close()

			t.Errorf("a health check of the %s server that crashes answers %s", p.language, answer.Status)
		}
	}

	if answer := send(t, p.notes, request("GET", "/notes/unknown", "")); !strings.HasPrefix(answer, "404 ") {
		t.Errorf("the %s server answers %s after the crash of a health check", p.language, answer)
	}

	p.askToEnd(t)

	if state, err := p.process.Wait(); err != nil || !state.Success() {
		t.Errorf("the %s server ends with %v and %v after the crash of a health check", p.language, state, err)
	}

	crashes := 0
	for _, line := range programtest.LogLines(t, p.log()) {
		if line.SeverityText == "ERROR" && strings.Contains(line.Body, textOfThePart(partInAHealthCheck)) {
			crashes++
		}
	}

	if crashes != checks {
		t.Errorf("the log of the %s server names %d crashes, want %d\n%s", p.language, crashes, checks, p.log())
	}
}

func placesOfTheCrashes(language string) iter.Seq2[string, placeOfACrash] {
	return func(yield func(string, placeOfACrash) bool) {
		for _, places := range []map[string]placeOfACrash{partsThatCrash[language], otherPartsThatCrash[language]} {
			for part, place := range places {
				if !yield(part, place) {
					return
				}
			}
		}
	}
}

func aCrashAfterTheLimitStillEndsTheServer(t *testing.T, p *program) {
	t.Helper()

	const longestStop = 5*time.Second + 5*time.Second

	p.env = []string{partToCrash + "=" + partAfterTheLimit}
	p.start(t)
	p.env = nil

	stream := eventsOf(t, p.notes)
	defer func() { _ = stream.Body.Close() }()

	p.askToEnd(t)

	timer := time.AfterFunc(longestStop, func() { _ = p.process.Kill() })
	defer timer.Stop()

	if state, err := p.process.Wait(); err != nil || state.ExitCode() != 1 {
		t.Errorf("the %s server with an open stream ends with %v and %v, want the exit code 1 within %s", p.language, state, err, longestStop)
	}

	if log := p.log(); !strings.Contains(log, textOfThePart(partAfterTheLimit)) {
		t.Errorf("the log of the %s server does not name the crash\n%s", p.language, log)
	}
}

func textOfThePart(part string) string { return "the part " + part + " crashes" }

func aCrashOutsideOfARequestEndsTheServer(t *testing.T, p *program) {
	t.Helper()

	for part := range partsThatCrash[p.language] {
		t.Run(p.language+" "+part, func(t *testing.T) {
			var stderr strings.Builder

			command := p.command(t)
			command.Env = []string{"HOME=" + t.TempDir(), "GAME_HEALTH_ADDR=" + programtest.FreeAddress(t), partToCrash + "=" + part}
			command.Stderr = &stderr

			if err := command.Start(); err != nil {
				t.Fatal(err)
			}

			timer := time.AfterFunc(longestEnd, func() { _ = command.Process.Kill() })
			defer timer.Stop()

			_ = command.Wait()

			if code := command.ProcessState.ExitCode(); code != 1 {
				t.Errorf("the program ends with %s, want the exit code 1", command.ProcessState)
			}

			for _, line := range programtest.LogLines(t, stderr.String()) {
				hasTheStack := p.language == "Rust" || strings.Contains(line.Body, "\n\ngoroutine ")

				if line.SeverityText != "ERROR" || !strings.Contains(line.Body, textOfThePart(part)) || !hasTheStack {
					t.Errorf("the program prints\n%+v\nwant ERROR, the text of the crash and in Go the stack", line)
				}
			}

			if stderr.Len() == 0 {
				t.Error("the program prints nothing about the crash")
			}
		})
	}
}
