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
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const longerThanEachHiddenLimit = 10 * time.Minute

type blockedLogin struct {
	answer  chan string
	release func()
}

func startWithABlockedLogin(t *testing.T, p *program, more ...string) blockedLogin {
	t.Helper()

	asked, released := make(chan struct{}, 1), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked <- struct{}{}
		<-released
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)

	login := blockedLogin{answer: make(chan string, 1), release: sync.OnceFunc(func() { close(released) })}
	t.Cleanup(login.release)

	p.start(t, append(more, "--google-verifier-jwks-url="+server.URL)...)

	address := p.players

	go func() { login.answer <- askForALogin(t, address) }()

	<-asked

	return login
}

func askForALogin(t *testing.T, address string) string {
	t.Helper()

	return send(t, address, requestOfALogin())
}

func requestOfALogin() string {
	token := encoded(fields{"typ": "JWT", "kid": "a", "alg": "RS256"}) + "." + encoded(fields{}) + ".YQ"

	return request("POST", "/tokens", `{"token":"`+token+`"}`)
}

func readSlowly(t *testing.T, p *program) func() {
	t.Helper()

	for _, letter := range strings.Split("abcdefghij", "") {
		send(t, p.notes, request("POST", "/notes", `{"links":{},"text":"`+strings.Repeat(letter, 1_000_000)+`","tone":"calm"}`))
	}

	reader := dial(t, p.notes)
	if err := reader.SetDeadline(time.Now().Add(longestLargeAnswer)); err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(reader, request("GET", "/authors/"+guest+"/notes", "")); err != nil {
		t.Fatal(err)
	}

	start := make([]byte, len("HTTP/1.1 200"))
	if _, err := io.ReadFull(reader, start); err != nil || string(start) != "HTTP/1.1 200" {
		t.Fatalf("%s starts a large answer with %q and the error %v", p.language, start, err)
	}

	return func() { _ = reader.Close() }
}

func statusesOfASlowClient(t *testing.T, address string, pause time.Duration, sent ...string) (string, time.Duration) {
	t.Helper()

	client, started := dial(t, address), time.Now()
	defer func() { _ = client.Close() }()

	go func() {
		for i, part := range sent {
			if i > 0 {
				time.Sleep(pause)
			}

			_, _ = io.WriteString(client, part)
		}
	}()

	answers, err := io.ReadAll(client)
	if err != nil && !errors.Is(err, syscall.ECONNRESET) {
		t.Errorf("the server does not end the connection of a slow client: %v", err)
	}

	statuses := []string{}
	for _, line := range regexp.MustCompile(`HTTP/1\.1 (\d+)`).FindAllStringSubmatch(string(answers), -1) {
		statuses = append(statuses, line[1])
	}

	return strings.Join(statuses, " "), time.Since(started)
}

func checkSlowClients(t *testing.T, p *program) {
	t.Helper()

	const (
		limit   = 2 * time.Second
		started = "GET /notes HTTP/1.1\r\nHost: a\r\n"
		note    = `{"links":{},"text":"slow","tone":"calm"}`

		lineOfHeaders = "ending a connection: the headers of a request did not arrive within 2s\n"
		lineOfAText   = "refusing writeNote: the text did not arrive within 2s\n"
	)

	open := strings.Replace(request("GET", "/other", ""), "Connection: close\r\n", "", 1)
	head := strings.TrimSuffix(request("POST", "/notes", note), note)

	p.start(t, "--rest-request-time-limit="+limit.String())

	events := eventsOf(t, p.notes)
	defer func() { _ = events.Body.Close() }()

	defer time.AfterFunc(longestAnswer, func() { _ = events.Body.Close() }).Stop()

	var clients sync.WaitGroup

	for name, client := range map[string]struct {
		pause     time.Duration
		sent      []string
		want      string
		isRefused bool
	}{
		"a client that sends nothing":                   {isRefused: true},
		"a client that stops in the headers":            {sent: []string{started}, isRefused: true},
		"a client that stops in its second headers":     {pause: limit / 4, sent: []string{open, started}, want: "404", isRefused: true},
		"a client that sends one request and a half":    {sent: []string{open + started}, want: "404", isRefused: true},
		"a client that sends nothing after an answer":   {sent: []string{open}, want: "404", isRefused: true},
		"a client that stops before its text":           {sent: []string{head}, want: "408", isRefused: true},
		"a client that stops in its text":               {sent: []string{head + note[:5]}, want: "408", isRefused: true},
		"a client that stops in its second text":        {sent: []string{open + head + note[:5]}, want: "404 408", isRefused: true},
		"a client that sends its text letter by letter": {pause: limit / 8, sent: append([]string{head}, strings.Split(note, "")...), want: "408", isRefused: true},
		"a client that sends its text in time":          {pause: limit / 4, sent: []string{head, note[:5], note[5:]}, want: "201"},
		"a client that sends its second text in time":   {pause: limit * 5 / 8, sent: []string{open, head + note[:5], note[5:]}, want: "404 201"},
	} {
		clients.Go(func() {
			statuses, took := statusesOfASlowClient(t, p.notes, client.pause, client.sent...)
			if statuses != client.want || client.isRefused && took < limit {
				t.Errorf("%s: %s gets the statuses %q after %s, want %q", p.language, name, statuses, took, client.want)
			}
		})
	}

	clients.Wait()
	time.Sleep(limit)

	slowHeaders, slowTexts := map[string]int{"Go": 4, "Rust": 3}[p.language], 4

	printed := p.printed(t)
	if strings.Count(printed, lineOfHeaders) != slowHeaders || strings.Count(printed, lineOfAText) != slowTexts || strings.Count(printed, "\n") != slowHeaders+slowTexts {
		t.Errorf("%s prints\n%s\nwant %d lines %q and %d lines %q", p.language, printed, slowHeaders, lineOfHeaders, slowTexts, lineOfAText)
	}

	send(t, p.notes, request("POST", "/notes", strings.Replace(note, "slow", "later", 1)))

	for lines := bufio.NewScanner(events.Body); ; {
		if !lines.Scan() {
			t.Fatalf("%s ends an event stream that is open longer than the requestTimeLimit: %v", p.language, lines.Err())
		}

		if strings.Contains(lines.Text(), "later") {
			return
		}
	}
}

func checkASlowMethod(t *testing.T, p *program) {
	t.Helper()

	login := startWithABlockedLogin(t, p, "--players-request-time-limit=1s")

	time.Sleep(3 * time.Second)
	login.release()

	if answer := <-login.answer; !strings.HasPrefix(answer, serviceUnavailable) {
		t.Errorf("%s answers a method that takes longer than the requestTimeLimit with %s, want %s", p.language, answer, serviceUnavailable)
	}

	if printed := p.printed(t); strings.Contains(printed, "cancel") || strings.Contains(printed, "did not arrive") {
		t.Errorf("%s ends a method after the requestTimeLimit\n%s", p.language, printed)
	}
}

func compareTheTimeLimitOfARequest(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const zero = "reading the parameter players_request_time_limit: the time is not above 0\n"

	for _, p := range []*program{inGo, inRust} {
		t.Run(p.language, func(t *testing.T) {
			checkSlowClients(t, p)
			checkASlowMethod(t, p)

			command := p.command(t, "--players-request-time-limit=0s", "--health-addr="+programtest.FreeAddress(t))
			command.Env = []string{"HOME=" + t.TempDir()}

			if printed, err := command.CombinedOutput(); err == nil || p.bodiesOf(t, string(printed)) != zero {
				t.Errorf("a requestTimeLimit of 0 ends with %v and prints %q, want %q", err, printed, zero)
			}
		})
	}
}

func sendAndAwaitTheEnd(t *testing.T, address, text string) {
	t.Helper()

	client := dial(t, address)
	t.Cleanup(func() { _ = client.Close() })

	if _, err := io.WriteString(client, text); err != nil {
		t.Fatal(err)
	}

	if _, err := io.Copy(io.Discard, client); err != nil && !errors.Is(err, syscall.ECONNRESET) {
		t.Errorf("%s does not end the connection: %v", address, err)
	}
}

func checkTheLinesOfDrops(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const tooSlow, tooLong = `ending a health check: it took longer than 1s\n`, `ending a health check: its request is longer than 8192 bytes\n`

	for p, wanted := range map[*program]map[string][2]int{
		inGo: {
			`http: Accept error: .*too many open files; retrying in .*\n`: {2, 100},
		},
		inRust: {
			`accepting no connection for 1s: Too many open files \(os error 24\)\n`:      {2, 4},
			`accepting no health check for 100ms: Too many open files \(os error 24\)\n`: {10, 35},
		},
	} {
		p.start(t)

		sendAndAwaitTheEnd(t, p.health, "")
		awaitTheLines(t, p, `\A`+tooSlow+`\z`)

		sendAndAwaitTheEnd(t, p.health, "GET /healthz HTTP/1.1\r\nX-Text: "+strings.Repeat("a", 9_000))
		awaitTheLines(t, p, `\A`+tooSlow+tooLong+`\z`)

		if used := programtest.CPUWithoutAFreeFile(t, p.process.Pid, p.notes, p.health); used > programtest.TimeWithoutAFreeFile/10 {
			t.Errorf("%s uses the CPU for %s in %s without a free file", p.language, used, programtest.TimeWithoutAFreeFile)
		}

		printed := p.printed(t)

		for line, count := range wanted {
			if got := len(regexp.MustCompile(line).FindAllString(printed, -1)); got < count[0] || got > count[1] {
				t.Errorf("%s prints %d lines %q, want from %d to %d\n%s", p.language, got, line, count[0], count[1], printed)
			}
		}
	}
}

func linesOfAStop(t *testing.T, p *program) string {
	t.Helper()

	startWithABlockedLogin(t, p, "--google-verifier-jwks-default-operation-time-limit=10m")

	tooLong := request("PUT", player, bodyWith(longestBody+1))
	if answer := send(t, p.players, tooLong); !strings.HasPrefix(answer, "413 ") {
		t.Errorf("%s answers a text that is too long with %s", p.language, shorten(answer))
	}

	defer readSlowly(t, p)()

	events := eventsOf(t, p.notes)
	defer func() { _ = events.Body.Close() }()

	unfinished, _, _ := startASlip(t, p)
	defer func() { _ = unfinished.Close() }()

	if err := p.process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	if state, err := p.process.Wait(); err != nil || !state.Success() {
		t.Errorf("%s ends with %v and %v", p.language, state, err)
	}

	lines := strings.SplitAfter(p.bodiesOf(t, p.log()), "\n")
	slices.Sort(lines)

	return strings.Join(lines, "")
}

func compareTheLogOfAStop(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const want = "ending checkToken: it still runs 5s after the stop signal\n" +
		"ending echoSlip: it still runs 5s after the stop signal\n" +
		"ending listNotes: it still runs 5s after the stop signal\n" +
		"ending watchNotes: it still runs 5s after the stop signal\n" +
		"refusing putPlayer: the text is longer than the limit of 2097152 bytes\n"

	for _, p := range []*program{inGo, inRust} {
		if got := linesOfAStop(t, p); got != want {
			t.Errorf("%s prints\n%s\nwant\n%s", p.language, got, want)
		}
	}
}

func compareTheTimeLimitOfALogin(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const (
		line = "calling the login server of GoogleVerifier: no answer came within the timeLimit of %s\n"
		zero = "reading the parameter google_verifier_jwks_default_operation_time_limit: the time is not above 0\n"
	)

	silent := programtest.SilentServer(t)

	for _, p := range []*program{inGo, inRust} {
		t.Run(p.language, func(t *testing.T) {
			t.Parallel()

			p.start(t, "--google-verifier-jwks-url=http://"+silent, fmt.Sprintf("--google-verifier-jwks-default-operation-time-limit=%.0fs", longerThanEachHiddenLimit.Seconds()))

			login := dial(t, p.players)
			defer func() { _ = login.Close() }()

			if _, err := io.WriteString(login, requestOfALogin()); err != nil {
				t.Fatal(err)
			}

			if limit := programtest.LimitOfTheConnection(t, p.process.Pid, silent); limit != programtest.NoLimit && limit < longerThanEachHiddenLimit {
				t.Errorf("the connection to the login server ends after %s with a timeLimit of %s", limit, longerThanEachHiddenLimit)
			}

			for scheme, limit := range map[string]time.Duration{"http": 500 * time.Millisecond, "https": 11 * time.Second} {
				p.start(t, "--google-verifier-jwks-url="+scheme+"://"+silent, "--google-verifier-jwks-default-operation-time-limit="+limit.String())

				asked := time.Now()
				if got := askForALogin(t, p.players); !strings.HasPrefix(got, serviceUnavailable) {
					t.Errorf("a login over %s gets %s, want %s", scheme, got, serviceUnavailable)
				}

				if took := time.Since(asked); took < limit {
					t.Errorf("a login over %s takes %s with a timeLimit of %s", scheme, took, limit)
				}

				want := fmt.Sprintf(line, limit)
				if printed := p.printed(t); strings.Count(printed, want) != 1 {
					t.Errorf("a login over %s prints not exactly one line %q\n%s", scheme, want, printed)
				}
			}

			command := p.command(t, "--google-verifier-jwks-default-operation-time-limit=0s", "--health-addr="+programtest.FreeAddress(t))
			command.Env = []string{"HOME=" + t.TempDir()}

			if printed, err := command.CombinedOutput(); err == nil || p.bodiesOf(t, string(printed)) != zero {
				t.Errorf("a time limit of 0 ends with %v and prints %q, want %q", err, printed, zero)
			}
		})
	}
}

func answersOfAFullServer(t *testing.T, p *program) map[string]string {
	t.Helper()

	whole := request("POST", "/slips/open", slip)
	login := startWithABlockedLogin(t, p, "--players-open-requests=1", "--rest-open-requests=1")

	answers := map[string]string{
		"a request above the limit":              send(t, p.players, strings.Replace(whole, "Host: a", "Host: a\r\nX-Text: private", 1)),
		"a request with a wrong text":            send(t, p.players, request("POST", "/slips/open", "{")),
		"a path without an operation":            send(t, p.players, request("GET", "/other", "")),
		"a server with a limit of its own":       send(t, p.notes, request("GET", "/authors/"+guest+"/notes", "")),
		"/healthz while every request is in use": programtest.Health(p.health, "/healthz"),
		"/readyz while every request is in use":  programtest.Health(p.health, "/readyz"),
	}

	login.release()

	answers["the open request"] = <-login.answer

	unfinished, answer, refused := startASlip(t, p)
	defer func() { _ = unfinished.Close() }()

	answers["a request beside an unfinished text"] = send(t, p.players, whole)

	if _, err := io.WriteString(unfinished, slip[1:]); err != nil {
		t.Fatal(err)
	}

	response, err := http.ReadResponse(answer, nil)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = response.Body.Close() }()

	answers["a request whose text ended later"] = response.Status

	events := eventsOf(t, p.notes)
	defer func() { _ = events.Body.Close() }()

	answers["a request beside an open stream"] = send(t, p.notes, request("GET", "/authors/"+guest+"/notes", ""))

	const line = "refusing echoSlip: the limit of 1 openRequests is reached\n"

	if printed := p.printed(t); strings.Count(printed, line) != 3+refused || strings.Contains(printed, "private") {
		t.Errorf("%s prints not exactly %d lines %q, or the content of a request\n%s", p.language, 3+refused, line, printed)
	}

	return answers
}

func startASlip(t *testing.T, p *program) (unfinished *net.TCPConn, answer *bufio.Reader, refused int) {
	t.Helper()

	head, _, _ := strings.Cut(request("POST", "/slips/open", slip, "Expect: 100-continue"), "\r\n\r\n")

	for end := time.Now().Add(longestAnswer); ; refused++ {
		unfinished = dial(t, p.players)
		answer = bufio.NewReader(unfinished)

		if _, err := io.WriteString(unfinished, head+"\r\n\r\n"+slip[:1]); err != nil {
			t.Fatal(err)
		}

		permission, err := http.ReadResponse(answer, nil)
		if err != nil {
			t.Fatalf("%s does not read the text of a request: %v", p.language, err)
		}

		if permission.StatusCode == http.StatusContinue {
			return unfinished, answer, refused
		}

		_ = permission.Body.Close()
		_ = unfinished.Close()

		if permission.StatusCode != http.StatusServiceUnavailable || time.Now().After(end) {
			t.Fatalf("%s does not read the text of a request: %s", p.language, permission.Status)
		}

		time.Sleep(time.Second / 10)
	}
}

func compareTheLimit(t *testing.T, inGo, inRust *program) {
	t.Helper()

	compared := comparison{}
	fromGo, fromRust := answersOfAFullServer(t, inGo), answersOfAFullServer(t, inRust)

	for what, start := range map[string]string{
		"a request above the limit":              serviceUnavailable,
		"a request with a wrong text":            "503 ",
		"a path without an operation":            "404 ",
		"a server with a limit of its own":       "200 ",
		"/healthz while every request is in use": programtest.HealthyAnswer,
		"/readyz while every request is in use":  programtest.HealthyAnswer,
		"the open request":                       serviceUnavailable,
		"a request beside an unfinished text":    serviceUnavailable,
		"a request whose text ended later":       "200 OK",
		"a request beside an open stream":        "200 ",
	} {
		compared.check(t, what, fromGo[what], fromRust[what])

		if !strings.HasPrefix(fromGo[what], start) {
			t.Errorf("%s gets %s, want %s", what, fromGo[what], start)
		}
	}

	for _, number := range []string{"0", "-1", "4294967296"} {
		for _, p := range []*program{inGo, inRust} {
			command := p.command(t, "--players-open-requests="+number, "--health-addr="+programtest.FreeAddress(t))
			command.Env = []string{"HOME=" + t.TempDir()}

			const want = "reading the parameter players_open_requests: the number is not from 1 to 4294967295\n"
			if printed, err := command.CombinedOutput(); err == nil || p.bodiesOf(t, string(printed)) != want {
				t.Errorf("%s with %s open requests ends with %v and prints %q, want %q", p.language, number, err, printed, want)
			}
		}
	}
}

func compareTheCostOfAWrongRequest(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const (
		longestErrorAnswer = 20_000
		longestLog         = 1_000
		mostMegabytes      = 300
		day                = `"2026-12-25"`
	)

	badges := func(name string, days ...string) string {
		return `"` + name + `":[` + strings.Join(days, ",") + `]`
	}

	manyNames := make([]string, 0, 90)
	for i := range 90 {
		manyNames = append(manyNames, badges(strings.Repeat("a", 20_000)+strconv.Itoa(i), `"x"`))
	}

	for name, sent := range map[string]string{
		"wrong texts below a long name":          badges(strings.Repeat("a", 1_900_000), slices.Repeat([]string{`"x"`}, 100)...),
		"wrong texts below a long name in signs": badges(strings.Repeat("é", 950_000), slices.Repeat([]string{`"x"`}, 100)...),
		"many right texts below a long name":     badges(strings.Repeat("a", 1_000_000), append(slices.Repeat([]string{day}, 70_000), `"x"`)...),
		"many wrong texts below a long name":     badges(strings.Repeat("a", 1_000_000), slices.Repeat([]string{`"x"`}, 250_000)...),
		"many long names":                        strings.Join(manyNames, ","),
	} {
		answers := map[*program]string{}

		for _, p := range []*program{inGo, inRust} {
			p.start(t)

			answers[p] = send(t, p.players, request("PUT", player, `{"alias":"Linus","homes":[],"badges":{`+sent+`}}`))

			used, log := p.megabytes(t, programtest.HighestMemory), len(must(os.ReadFile(p.stderr)))
			if !strings.HasPrefix(answers[p], "400 ") || len(answers[p]) > 2*longestErrorAnswer || used > mostMegabytes || log > longestLog {
				t.Errorf("%s answers %s with %d letters, %d megabytes and %d bytes in the log: %s", p.language, name, len(answers[p]), used, log, shorten(answers[p]))
			}

			t.Logf("%s answers %s with %d letters and %d megabytes", p.language, name, len(answers[p]), used)
		}

		if answers[inGo] != answers[inRust] {
			t.Errorf("%s\nGo   %s\nRust %s", name, shorten(answers[inGo]), shorten(answers[inRust]))
		}
	}
}

func (p *program) megabytes(t *testing.T, kind string) int {
	t.Helper()

	return programtest.Megabytes(t, p.process.Pid, kind)
}

func memoryWithUnfinishedTexts(t *testing.T, p *program, raw, answer string) (before, most, after int) {
	t.Helper()

	const (
		clients = 300
		now     = "VmRSS:"
	)

	before = p.megabytes(t, now)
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

		most = max(most, p.megabytes(t, now))
	}

	close(release)
	running.Wait()

	return before, most, p.megabytes(t, now)
}

type unreadText struct {
	method, target, token, kind string
	length                      int
}

var unreadTexts = map[string]unreadText{
	"401": {http.MethodPost, "/notes", "another", "application/json", 100_000},
	"404": {http.MethodPost, "/other", ticket, "application/json", 100_000},
	"405": {http.MethodPut, "/notes", ticket, "application/json", 100_000},
	"413": {http.MethodPost, "/notes", ticket, "application/json", 3_000_000},
	"415": {http.MethodPost, "/notes", ticket, "text/plain", 100_000},
}

func statusOf(client *http.Client, address string, sent unreadText) string {
	text := `{"links":{},"tone":"calm","text":"` + strings.Repeat("a", sent.length) + `"}`

	asked, err := http.NewRequest(sent.method, "http://"+address+sent.target, strings.NewReader(text))
	if err != nil {
		return err.Error()
	}

	asked.Header.Set("Authorization", "Bearer "+sent.token)
	asked.Header.Set("Content-Type", sent.kind)

	answer, err := client.Do(asked)
	if err != nil {
		return err.Error()
	}

	defer func() { _ = answer.Body.Close() }()

	if _, err := io.Copy(io.Discard, answer.Body); err != nil {
		return err.Error()
	}

	return strconv.Itoa(answer.StatusCode)
}

func countOfAnswers(address string, sent unreadText, requests, atOnce int) map[string]int {
	client := &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone(), Timeout: longestAnswer}
	defer client.CloseIdleConnections()

	answers := make(chan string, requests)

	var running sync.WaitGroup

	for worker := range atOnce {
		running.Go(func() {
			for i := worker; i < requests; i += atOnce {
				answers <- statusOf(client, address, sent)
			}
		})
	}

	running.Wait()
	close(answers)

	counted := map[string]int{}
	for answer := range answers {
		counted[answer]++
	}

	return counted
}

func compareTheAnswersToUnreadTexts(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const requests = 100

	for _, p := range []*program{inGo, inRust} {
		p.start(t)

		for status, sent := range unreadTexts {
			if got := countOfAnswers(p.notes, sent, requests, 1); got[status] != requests {
				t.Errorf("%s answers %d requests with %v, want %s for each", p.language, requests, got, status)
			}
		}

		p.start(t, "--rest-open-requests=1")

		complete := unreadText{http.MethodPost, "/notes", ticket, "application/json", 100_000}
		if got := countOfAnswers(p.notes, complete, requests, 20); got["201"]+got["503"] != requests || got["503"] == 0 {
			t.Errorf("%s with one open request answers %d requests with %v, want only 201 and 503", p.language, requests, got)
		}
	}
}

func headOf(sent unreadText) string {
	head, _, _ := strings.Cut(request(sent.method, sent.target, "", "Authorization: Bearer "+sent.token, "Content-Type: "+sent.kind), "\r\n\r\n")

	return strings.Replace(head, "Connection: close\r\n", "", 1) + "\r\n"
}

func compareTheTextsAfterAnAnswer(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const (
		limit   = 3 * time.Second
		refused = `\Arefusing writeNote: the text is longer than the limit of 2097152 bytes\n(refusing writeNote: the limit of 1 openRequests is reached\n){2}`
	)

	drops := map[*program]string{
		inGo:   refused + `\z`,
		inRust: refused + `ending a connection: the client kept it open for 500ms after the answer, and at least [1-9]\d* bytes of its request are dropped\n\z`,
	}

	texts := map[string]programtest.LateText{
		"parts above the limit":                      programtest.LatePartsAfter(headOf(unreadTexts["413"]), http.StatusRequestEntityTooLarge),
		"parts above the limit after a permission":   programtest.LatePartsAfter(headOf(unreadTexts["413"])+"Expect: 100-continue\r\n", http.StatusRequestEntityTooLarge),
		"a text for an operation without a text":     programtest.LateTextAfter(headOf(unreadText{method: http.MethodGet, target: "/authors/" + guest + "/notes", token: ticket}), http.StatusOK),
		"a text for an operation without any answer": programtest.LateTextAfter(headOf(unreadText{method: http.MethodDelete, target: "/notes/" + guest + "-a", token: ticket}), http.StatusNoContent),
	}
	note := request("POST", "/notes", `{"links":{},"tone":"calm","text":"a"}`)

	strangers := map[string]programtest.LateText{}

	for name, sent := range unreadTexts {
		status := must(strconv.Atoi(name))
		late := programtest.LateTextAfter(headOf(sent), status)

		if status == http.StatusRequestEntityTooLarge || status == http.StatusUnsupportedMediaType {
			texts["a text with the status "+name] = late
		} else {
			strangers[name] = late
		}
	}

	tooLong := texts["a text with the status 413"]

	for _, p := range []*program{inGo, inRust} {
		t.Run(p.language, func(t *testing.T) {
			p.start(t)

			if answer := send(t, p.notes, note); !strings.HasPrefix(answer, "201 ") {
				t.Fatalf("%s answers a new note with %s", p.language, shorten(answer))
			}

			programtest.CheckThatTheServerReadsTheTextAfterItsAnswer(t, p.notes, texts)

			p.start(t, "--rest-open-requests=1")

			client := dial(t, p.notes)
			defer func() { _ = client.Close() }()

			if _, err := io.WriteString(client, tooLong.Before); err != nil {
				t.Fatal(err)
			}

			start := make([]byte, len("HTTP/1.1 413 "))
			if _, err := io.ReadFull(client, start); err != nil || string(start) != "HTTP/1.1 413 " {
				t.Errorf("%s answers a text above the limit with %q and the error %v", p.language, start, err)
			}

			if answer := send(t, p.notes, note); !strings.HasPrefix(answer, "503 ") {
				t.Errorf("%s with one open request answers a client during the rest of a refused text with %s, want 503", p.language, shorten(answer))
			}

			unread := request("POST", "/notes", strings.Repeat("a", 100_000))
			sendAndAwaitTheEnd(t, p.notes, strings.Replace(unread, "Content-Length: 100000", "Content-Length: 200000", 1))

			awaitTheLines(t, p, drops[p])

			if _, err := io.WriteString(client, tooLong.After); err != nil {
				t.Errorf("%s does not read the rest of a refused text: %v", p.language, err)
			}

			if _, err := io.Copy(io.Discard, client); err != nil {
				t.Errorf("%s ends the connection after the rest of a refused text with %v", p.language, err)
			}

			answer := send(t, p.notes, note)
			for end := time.Now().Add(longestAnswer); strings.HasPrefix(answer, "503 ") && time.Now().Before(end); answer = send(t, p.notes, note) {
				time.Sleep(time.Second / 10)
			}

			if !strings.HasPrefix(answer, "201 ") {
				t.Errorf("%s with one open request answers a client after the rest of a refused text with %s, want 201", p.language, shorten(answer))
			}

			p.start(t, "--rest-request-time-limit="+limit.String())

			statuses, took := statusesOfASlowClient(t, p.notes, 0, tooLong.Before)
			if statuses != "413" || took < limit || took > 2*limit {
				t.Errorf("%s gives a client that stops in a refused text the statuses %q and ends after %s, want 413 and an end after %s", p.language, statuses, took, limit)
			}

			awaitTheLines(t, p, `\Arefusing writeNote: the text is longer than the limit of 2097152 bytes\nrefusing writeNote: the text did not arrive within 3s\n\z`)

			p.start(t, "--rest-open-requests=2")
			checkThatStrangersHoldNoPlace(t, p, strangers, note)
		})
	}
}

func compareTheLimitOfTheHeaders(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const (
		longest = 65_536
		refused = "431 Request Header Fields Too Large"
	)

	target := "/authors/" + guest + "/notes"
	short := request("GET", target, "", "X-Text: ")
	filled := func(length int) string {
		return strings.Replace(short, "X-Text: ", "X-Text: "+strings.Repeat("a", length-len(short)), 1)
	}
	kept := func(raw string) string { return strings.Replace(raw, "Connection: close\r\n", "", 1) }
	unfinished := filled(2 * longest)[:longest+1]

	for _, p := range []*program{inGo, inRust} {
		p.start(t)

		for name, test := range map[string]struct{ sent, want []string }{
			"headers of the longest length":                       {[]string{filled(longest)}, []string{"200 OK"}},
			"headers with one byte too many":                      {[]string{filled(longest + 1)}, []string{refused}},
			"long headers without an end":                         {[]string{unfinished}, []string{refused}},
			"long headers after a request on the same connection": {[]string{kept(short), filled(2 * longest)}, []string{"200 OK", refused}},
			"a text above the limit of the headers":               {[]string{request("POST", "/notes", `{"links":{},"tone":"calm","text":"a"}`+strings.Repeat(" ", 2*longest))}, []string{"201 Created"}},
		} {
			if got := statusesOf(t, p.notes, test.sent...); !slices.Equal(got, test.want) {
				t.Errorf("%s answers %s with %q, want %q", p.language, name, got, test.want)
			}
		}

		const startOfARefusal = "HTTP/1.1 431 "

		for i := range len(startOfARefusal) {
			note := request("POST", "/notes", `{"links":{},"tone":"calm","text":"`+strings.Repeat("a", i)+strings.Repeat(startOfARefusal, 1000)+`"}`)

			if got := statusesOf(t, p.notes, note); !slices.Equal(got, []string{"201 Created"}) {
				t.Errorf("%s answers a note about the status 431 with %q", p.language, got)
			}

			if got := statusesOf(t, p.notes, short); !slices.Equal(got, []string{"200 OK"}) {
				t.Errorf("%s gives the notes about the status 431 with %q", p.language, got)
			}
		}

		awaitTheLines(t, p, `\A(refusing a request: its headers are longer than the limit of 65536 bytes\n){3}\z`)
	}
}

func statusesOf(t *testing.T, address string, requests ...string) []string {
	t.Helper()

	client := dial(t, address)
	defer func() { _ = client.Close() }()

	if err := client.SetDeadline(time.Now().Add(longestAnswer / 6)); err != nil {
		t.Fatal(err)
	}

	answers, statuses := bufio.NewReader(client), []string{}

	for _, raw := range requests {
		go func() { _, _ = io.WriteString(client, raw) }()

		answer, err := http.ReadResponse(answers, nil)
		if err != nil {
			return append(statuses, err.Error())
		}

		if _, err := io.Copy(io.Discard, answer.Body); err != nil {
			t.Errorf("reading the answer %s: %v", answer.Status, err)
		}

		statuses = append(statuses, answer.Status)
	}

	return statuses
}

func compareTheStopDuringARefusedText(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const longestStop = 2 * time.Second

	sent := programtest.LateTextAfter(headOf(unreadTexts["413"]), http.StatusRequestEntityTooLarge).Before

	for _, p := range []*program{inGo, inRust} {
		p.start(t)

		client := dial(t, p.notes)
		defer func() { _ = client.Close() }()

		if _, err := io.WriteString(client, sent); err != nil {
			t.Fatal(err)
		}

		if line, err := bufio.NewReader(client).ReadString('\n'); err != nil || !strings.HasPrefix(line, "HTTP/1.1 413 ") {
			t.Errorf("%s answers a text above the limit with %q and the error %v", p.language, line, err)
		}

		began := time.Now()

		if err := p.process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}

		if state, err := p.process.Wait(); err != nil || !state.Success() {
			t.Errorf("%s ends with %v and %v", p.language, state, err)
		}

		if took := time.Since(began); took > longestStop {
			t.Errorf("%s ends %s after the stop signal during a refused text, want at most %s", p.language, took, longestStop)
		}

		const want = "refusing writeNote: the text is longer than the limit of 2097152 bytes\n" +
			"ending writeNote: the server stops before the rest of the text has arrived\n"

		if got := p.bodiesOf(t, p.log()); got != want {
			t.Errorf("%s prints\n%s\nwant\n%s", p.language, got, want)
		}
	}
}

func checkThatStrangersHoldNoPlace(t *testing.T, p *program, strangers map[string]programtest.LateText, note string) {
	t.Helper()

	const connectionsForAStatus = 3

	for status, sent := range strangers {
		for range connectionsForAStatus {
			stranger := dial(t, p.notes)
			defer func() { _ = stranger.Close() }()

			if _, err := io.WriteString(stranger, sent.Before); err != nil {
				t.Fatal(err)
			}

			if line, err := bufio.NewReader(stranger).ReadString('\n'); err != nil || !strings.HasPrefix(line, "HTTP/1.1 "+status+" ") {
				t.Errorf("%s answers an unfinished text of a stranger with %q and the error %v, want %s", p.language, line, err, status)
			}
		}
	}

	if answer := send(t, p.notes, note); !strings.HasPrefix(answer, "201 ") {
		t.Errorf("%s with two open requests answers a valid login behind %d unfinished texts of strangers with %s, want 201", p.language, len(strangers)*connectionsForAStatus, shorten(answer))
	}
}

func awaitTheLines(t *testing.T, p *program, want string) {
	t.Helper()

	lines := regexp.MustCompile(want)
	printed := p.printed(t)

	for end := time.Now().Add(longestAnswer); !lines.MatchString(printed) && time.Now().Before(end); printed = p.printed(t) {
		time.Sleep(time.Second / 10)
	}

	if !lines.MatchString(printed) {
		t.Errorf("%s prints %q, want %q", p.language, printed, want)
	}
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
