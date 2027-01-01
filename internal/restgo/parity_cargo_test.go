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
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	longestAnswer      = time.Minute
	longestLargeAnswer = 5 * time.Minute
	mostDifferences    = 40
)

var (
	listening = regexp.MustCompile(`^LISTENING (\d+)\n$`)
	requestID = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

type program struct {
	language string
	players  string
	notes    string
	health   string
	root     string
	bin      string
	probe    string
	stderr   string
	env      []string
	process  *os.Process

	observability string
	measurements  string
}

func (p *program) command(t *testing.T, more ...string) *exec.Cmd {
	t.Helper()

	settings := []string{"--ticket-verifier-secret-id=" + guest, "--ticket-verifier-secret-secret=" + ticket, "--google-verifier-jwks-audience=" + audience}
	command := exec.Command(p.bin, append(settings, more...)...)
	command.Dir = t.TempDir()

	return command
}

func (p *program) start(t *testing.T, more ...string) {
	t.Helper()

	p.health = programtest.FreeAddress(t)

	command := p.command(t, more...)
	p.observability = filepath.Join(command.Dir, "observability")
	command.Env = append([]string{"HOME=" + t.TempDir(), "GAME_HEALTH_ADDR=" + p.health}, p.env...)

	p.stderr = filepath.Join(t.TempDir(), "stderr")

	stderr, err := os.Create(p.stderr)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = stderr.Close() }()

	command.Stderr = stderr

	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = command.Process.Kill()
		_ = command.Wait()
	})

	p.process = command.Process
	output := bufio.NewReader(stdout)

	for _, address := range []*string{&p.players, &p.notes} {
		line, err := output.ReadString('\n')

		port := listening.FindStringSubmatch(line)
		if err != nil || port == nil {
			t.Fatalf("the %s program prints %q and the error %v", p.language, line, err)
		}

		*address = "127.0.0.1:" + port[1]
	}
}

func buildGo(t *testing.T) *program {
	t.Helper()

	root := goprogramtest.Copy(t, "testdata/go")
	goprogramtest.DeclarePlayers(t, root)
	declareTheInjection(t, root)
	declareTheLimitOfThePlaces(t, root)
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "vet", "./...")

	if findings, err := goldenpath.Check(goldenpath.Options{Layout: "go", RootDir: root}); err != nil || len(findings) > 0 {
		t.Errorf("the layers of the program: %v and the error %v", findings, err)
	}

	programtest.Write(t, root, "internal/util/requestids/request_ids_test.go", requestIDsTest)
	programtest.Write(t, root, "internal/util/logs/own_lines_test.go", ownLinesTest)
	programtest.Write(t, root, "internal/util/logs/hidden_secrets_test.go", hiddenSecretsTest)
	programtest.Write(t, root, "internal/driver/restdriver/crash_test.go", crashTest)
	goprogramtest.Go(t, root, "test", "./internal/util/requestids", "./internal/util/logs", "./internal/driver/restdriver")

	pause := fmt.Sprintf("pauseBetweenFetches = %d * time.Second", pauseBetweenFetches/time.Second)
	goprogramtest.Change(t, root, "internal/adapter/googleverifieradapter/zz_generated.jwks.go", "pauseBetweenFetches = 60 * time.Second", pause)

	const sender = "internal/controller/outboxcontroller/zz_generated.controller.go"
	goprogramtest.Change(t, root, sender, "pauseBetweenLooks   = 5 * time.Second", "pauseBetweenLooks   = 50 * time.Millisecond")
	goprogramtest.Change(t, root, sender, "longestPause        = time.Minute", "longestPause        = 200 * time.Millisecond")
	goprogramtest.Change(t, root, sender, "	sent := delivery{", fmt.Sprintf("	if events[0].ID == %q {\n		panic(%q)\n	}\n\n	sent := delivery{", idOfACrash, textOfACrash))

	for part, place := range placesOfTheCrashes("Go") {
		crash := fmt.Sprintf("if os.Getenv(%q) == %q { panic(%q) }; ", partToCrash, part, textOfThePart(part))
		goprogramtest.Change(t, root, place.file, place.call, crash+place.call)
	}

	goprogramtest.Write(t, root, "cmd/probe/main.go", goprogramtest.Read(t, "testdata/probe", "probe.go"))

	built := t.TempDir()
	measurements := programtest.Read(t, root, observability.CatalogFile)
	p := &program{language: "Go", root: root, bin: filepath.Join(built, "players"), probe: filepath.Join(built, "probe"), measurements: measurements}
	p.compile(t)

	return p
}

func buildRust(t *testing.T) *program {
	t.Helper()

	root := programtest.Copy(t, "testdata/rust")
	goprogramtest.DeclarePlayers(t, root)
	declareTheInjection(t, root)
	declareTheLimitOfThePlaces(t, root)
	programtest.Build(t, root)

	pause := fmt.Sprintf("PAUSE_BETWEEN_FETCHES: Duration = Duration::from_secs(%d)", pauseBetweenFetches/time.Second)
	programtest.Change(t, root, "src/adapter/zz_generated_google_verifier_jwks.rs", "PAUSE_BETWEEN_FETCHES: Duration = Duration::from_secs(60)", pause)

	const sender = "src/controller/zz_generated_outbox_controller_impl.rs"
	programtest.Change(t, root, sender, "PAUSE_BETWEEN_LOOKS: Duration = Duration::from_secs(5)", "PAUSE_BETWEEN_LOOKS: Duration = Duration::from_millis(50)")
	programtest.Change(t, root, sender, "LONGEST_PAUSE: Duration = Duration::from_secs(60)", "LONGEST_PAUSE: Duration = Duration::from_millis(200)")
	programtest.Change(t, root, sender, "        let is_full = ", fmt.Sprintf("        assert!(events[0].id != %q, %q);\n        let is_full = ", idOfACrash, textOfACrash))

	for part, place := range placesOfTheCrashes("Rust") {
		crash := fmt.Sprintf("if std::env::var(%q).as_deref() == Ok(%q) { panic!(%q) }; ", partToCrash, part, textOfThePart(part))
		programtest.Change(t, root, place.file, place.call, crash+place.call)
	}

	goprogramtest.Write(t, root, "src/bin/probe.rs", goprogramtest.Read(t, "testdata/probe", "probe.rs"))

	target := t.TempDir()
	measurements := programtest.Read(t, root, observability.CatalogFile)
	p := &program{language: "Rust", root: root, bin: filepath.Join(target, "debug", "players"), probe: filepath.Join(target, "debug", "probe"), measurements: measurements}
	p.compile(t)

	return p
}

func send(t *testing.T, address, raw string) string {
	t.Helper()

	connection, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = connection.Close() }()

	if err := connection.SetDeadline(time.Now().Add(longestAnswer)); err != nil {
		t.Fatal(err)
	}

	go func() { _, _ = io.WriteString(connection, raw) }()

	method, _, _ := strings.Cut(raw, " ")

	response, err := http.ReadResponse(bufio.NewReader(connection), &http.Request{Method: method})
	if err != nil {
		return "no answer: " + err.Error()
	}

	body, err := io.ReadAll(response.Body)
	if err != nil {
		return "a broken body: " + err.Error()
	}

	shown := fmt.Sprintf("%d %q", response.StatusCode, body)

	for _, name := range []string{"Content-Type", "Content-Length", "Allow", "Cache-Control", "Retry-After", "Traceparent", "Www-Authenticate"} {
		shown += fmt.Sprintf(" %s=%q", name, response.Header.Get(name))
	}

	return fmt.Sprintf("%s requestId=%t", shown, requestID.MatchString(response.Header.Get("X-Request-Id")))
}

func shorten(text string) string {
	if len(text) > 500 {
		return text[:250] + " and more " + text[len(text)-250:]
	}

	return text
}

func firstEvents(t *testing.T, p *program) string {
	t.Helper()

	response := eventsOf(t, p.notes)

	defer func() { _ = response.Body.Close() }()

	for _, text := range []string{"first", "<second>"} {
		send(t, p.notes, request("POST", "/notes", `{"links":{},"text":"`+text+`","tone":"very-loud"}`))
	}

	events := bufio.NewReader(response.Body)
	shown := response.Header.Get("Content-Type") + " " + response.Header.Get("Cache-Control") + "\n"

	for range 3 {
		shown += nextFrame(t, p, events)
	}

	return shown
}

func missingNotesOfClientsThatLeft(t *testing.T, p *program) string {
	t.Helper()

	waiting := []string{}

	for i := range 20 {
		text := fmt.Sprintf("left-%d", i)
		waiting = append(waiting, "/notes/"+guest+"-"+text)

		connection, err := net.Dial("tcp", p.notes)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(connection, request("POST", "/notes", `{"links":{},"text":"`+text+`","tone":"calm"}`)); err != nil {
			t.Fatal(err)
		}

		_ = connection.Close()
	}

	return strings.Join(p.unsaved(t, waiting, longestAnswer), " ")
}

func (p *program) unsaved(t *testing.T, waiting []string, limit time.Duration) []string {
	t.Helper()

	for end := time.Now().Add(limit); len(waiting) > 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		waiting = slices.DeleteFunc(waiting, func(note string) bool { return strings.HasPrefix(send(t, p.notes, request("GET", note, "")), "200 ") })
	}

	return waiting
}

func printerOfTheOutbox(t *testing.T) string {
	t.Helper()

	root, bin := t.TempDir(), filepath.Join(t.TempDir(), "outbox")
	for _, file := range []string{"go/go.mod", "go/go.sum", "outbox/main.go"} {
		goprogramtest.Write(t, root, filepath.Base(file), goprogramtest.Read(t, "testdata", file))
	}

	goprogramtest.Go(t, root, "build", "-o", bin, ".")

	return bin
}

func theUserOfTheTicketReachesTheOutbox(t *testing.T, p *program, printer string) {
	t.Helper()

	database := filepath.Join(t.TempDir(), "notes.db")
	p.start(t, "--notes-storage=sqlite", "--notes-storage-sqlite-path="+database)

	for _, step := range []struct{ request, status string }{
		{request("POST", "/notes", `{"links":{},"text":"bread","tone":"calm"}`), "201 "},
		{request("DELETE", "/notes/"+guest+"-bread", ""), "204 "},
		{request("POST", "/notes", `{"links":{},"text":"milk","tone":"calm"}`, "Authorization: Bearer wrong"), "401 "},
	} {
		if answer := send(t, p.notes, step.request); !strings.HasPrefix(answer, step.status) {
			t.Fatalf("%s answers %s, want %s", p.language, answer, step.status)
		}
	}

	events, err := exec.Command(printer, database, "SELECT json_remove(event, '$.time', '$.changedFields') FROM outbox ORDER BY position").CombinedOutput()

	const want = `{"object":"Note","objectId":"` + guest + `-bread","change":"created","action":"Note.write","userId":"` + guest + `"}
{"object":"Note","objectId":"` + guest + `-bread","change":"deleted","action":"Note.remove","userId":"` + guest + `"}
`
	if err != nil || string(events) != want {
		t.Errorf("the outbox of the %s program holds, with the error %v\n%s\nwant\n%s", p.language, err, events, want)
	}
}

type comparison struct{ differences int }

func (c *comparison) check(t *testing.T, what, fromGo, fromRust string) {
	t.Helper()

	if fromGo == fromRust {
		return
	}

	if c.differences++; c.differences <= mostDifferences {
		t.Errorf("%d. difference: %s\nGo   %s\nRust %s", c.differences, shorten(what), shorten(fromGo), shorten(fromRust))
	}
}

func TestGoAndRustAnswerEveryRequestInTheSameWay(t *testing.T) {
	inGo, inRust := buildGo(t), buildRust(t)

	t.Run("requests", func(t *testing.T) {
		inGo.start(t)
		inRust.start(t)

		compared := comparison{}

		for _, sent := range requestsForPlayers() {
			compared.check(t, sent, send(t, inGo.players, sent), send(t, inRust.players, sent))
		}

		for _, sent := range requestsForNotes() {
			compared.check(t, sent, send(t, inGo.notes, sent), send(t, inRust.notes, sent))
		}

		compared.check(t, "the stream", firstEvents(t, inGo), firstEvents(t, inRust))

		for _, p := range []*program{inGo, inRust} {
			const position = `"position":{"x":3,"y":5}`

			answer := send(t, p.players, request("PUT", player, `{"alias":"Linus","homes":[],`+position+`}`))
			if !strings.Contains(strings.ReplaceAll(answer, `\"`, `"`), position) {
				t.Errorf("the controller in %s does not get %s: %s", p.language, position, answer)
			}

			if missing := missingNotesOfClientsThatLeft(t, p); missing != "" {
				t.Errorf("%s does not save the notes of clients that left: %s", p.language, missing)
			}
		}
	})

	t.Run("the trace of a client", func(t *testing.T) { checkTheTraceOfAClient(t, inGo, inRust) })
	t.Run("the data for the collector", func(t *testing.T) { checkTheSentData(t, inGo, inRust) })
	t.Run("the list of measurements", func(t *testing.T) { checkTheMeasurements(t, inGo, inRust) })
	t.Run("a collector that never answers", func(t *testing.T) { checkAServerWithASilentCollector(t, inGo, inRust) })
	t.Run("the files of a server without an address", func(t *testing.T) { compareTheRecordedRequests(t, inGo, inRust) })
	t.Run("the form of every error", func(t *testing.T) { checkTheFormOfEveryError(t, inGo, inRust) })
	t.Run("the cost of a wrong request", func(t *testing.T) { compareTheCostOfAWrongRequest(t, inGo, inRust) })
	t.Run("connections", func(t *testing.T) { compareConnections(t, inGo, inRust) })
	t.Run("open requests", func(t *testing.T) { compareTheLimit(t, inGo, inRust) })
	t.Run("the memory of strangers", func(t *testing.T) { compareTheMemoryOfStrangers(t, inGo, inRust) })
	t.Run("answers to texts that nobody reads", func(t *testing.T) { compareTheAnswersToUnreadTexts(t, inGo, inRust) })
	t.Run("texts that arrive after the answer", func(t *testing.T) { compareTheTextsAfterAnAnswer(t, inGo, inRust) })
	t.Run("the limit of the headers", func(t *testing.T) { compareTheLimitOfTheHeaders(t, inGo, inRust) })
	t.Run("clients that read slowly or not at all", func(t *testing.T) { compareTheReaders(t, inGo, inRust) })
	t.Run("streams that continue", func(t *testing.T) { compareTheStreamsThatContinue(t, inGo, inRust) })
	t.Run("the memory of streams that nobody reads", func(t *testing.T) { compareTheMemoryOfSilentStreams(t, inGo, inRust) })
	t.Run("the stop during a refused text", func(t *testing.T) { compareTheStopDuringARefusedText(t, inGo, inRust) })
	t.Run("the log lines of requests", func(t *testing.T) { checkTheLogLinesOfRequests(t, inGo, inRust) })
	t.Run("the user of a request", func(t *testing.T) { checkTheUserOfARequest(t, inGo, inRust) })
	t.Run("the end of a stream", func(t *testing.T) { checkTheEndOfAStream(t, inGo, inRust) })
	t.Run("the log line of a crash", func(t *testing.T) { checkTheLogLineOfACrash(t, inGo, inRust) })
	t.Run("a crash outside of a request", func(t *testing.T) {
		for _, p := range []*program{inGo, inRust} {
			aCrashOutsideOfARequestEndsTheServer(t, p)
		}
	})
	t.Run("a crash inside a health check", func(t *testing.T) {
		for _, p := range []*program{inGo, inRust} {
			aCrashInsideAHealthCheckEndsOnlyThisCheck(t, p)
		}
	})
	t.Run("a crash after the limit of a stop", func(t *testing.T) { aCrashAfterTheLimitStillEndsTheServer(t, inRust) })
	t.Run("the log of a stop", func(t *testing.T) { compareTheLogOfAStop(t, inGo, inRust) })
	t.Run("the time limit of a request", func(t *testing.T) { compareTheTimeLimitOfARequest(t, inGo, inRust) })
	t.Run("the log of drops", func(t *testing.T) { checkTheLinesOfDrops(t, inGo, inRust) })
	t.Run("the time limit of a login", func(t *testing.T) { compareTheTimeLimitOfALogin(t, inGo, inRust) })
	t.Run("tokens", func(t *testing.T) { compareTokens(t, inGo, inRust) })
	t.Run("clients", func(t *testing.T) { compareTheClients(t, inGo, inRust) })
	t.Run("clients with fake servers", func(t *testing.T) { compareTheClientsWithFakeServers(t, inGo, inRust) })
	t.Run("clients and redirects to another server", func(t *testing.T) { compareTheRedirectsToAnotherServer(t, inGo, inRust) })
	t.Run("clients without a server", func(t *testing.T) { compareTheClientsWithoutAServer(t, inGo, inRust) })
	t.Run("programs with a client", func(t *testing.T) { compareProgramsWithAClient(t, inGo, inRust) })
	t.Run("the connection of a client", func(t *testing.T) { onlyTheTimeLimitEndsAConnectionOfAClient(t, inGo, inRust) })
	t.Run("a login through a client", func(t *testing.T) { compareTheLoginThroughAClient(t, inGo, inRust) })
	t.Run("a setting without a UUID", func(t *testing.T) { aSettingWithoutAUUIDEndsTheStart(t, inGo, inRust) })
	t.Run("errors on request", func(t *testing.T) { compareTheInjection(t, inGo, inRust) })
	t.Run("errors on request in clients", func(t *testing.T) { compareTheInjectionIntoClients(t, inGo, inRust) })
	t.Run("concurrent calls of a client", func(t *testing.T) { bothLanguagesLimitTheConcurrentCalls(t, inGo, inRust) })
	t.Run("a wrong limit of concurrent calls", func(t *testing.T) { aWrongLimitOfConcurrentCallsIsFound(t, inGo, inRust) })
	t.Run("the longest log line", func(t *testing.T) { compareTheLongestLine(t, inGo, inRust) })
	t.Run("outbox", func(t *testing.T) {
		printer := printerOfTheOutbox(t)

		for _, p := range []*program{inGo, inRust} {
			theUserOfTheTicketReachesTheOutbox(t, p, printer)
		}

		t.Run("many deaths", func(t *testing.T) { noDeathLosesAnEvent(t, inGo, inRust, printer) })
		t.Run("a stop", func(t *testing.T) { aStopSendsTheLastEvents(t, inGo, inRust, printer) })
		t.Run("a crash", func(t *testing.T) { aCrashOfTheSenderEndsTheProgram(t, inGo, inRust, printer) })
		t.Run("a stop without a collector", func(t *testing.T) { aStopNamesTheEventsThatWait(t, inGo, inRust, printer) })
	})
	t.Run("the severity of each event", checkThatEachEventWasSeen)
}

func (p *program) printed(t *testing.T) string {
	t.Helper()

	return p.bodiesOf(t, programtest.CompleteLines(p.log()))
}

func (p *program) log() string {
	return string(must(os.ReadFile(p.stderr)))
}
