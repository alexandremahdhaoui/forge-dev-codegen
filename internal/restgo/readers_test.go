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
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	lengthOfALargeNote = 2_000_000
	countOfLargeNotes  = 6
	lengthOfAllNotes   = countOfLargeNotes * lengthOfALargeNote
)

func writeLargeNotes(t *testing.T, p *program) {
	t.Helper()

	for i := range countOfLargeNotes {
		text := strconv.Itoa(i) + strings.Repeat("a", lengthOfALargeNote)
		if answer := send(t, p.notes, request("POST", "/notes", `{"links":{},"tone":"calm","text":"`+text+`"}`)); !strings.HasPrefix(answer, "201 ") {
			t.Fatalf("%s answers a large note with %.200s", p.language, answer)
		}
	}
}

func askWithoutReading(t *testing.T, p *program, raw string) io.Reader {
	t.Helper()

	client := dial(t, p.notes)
	t.Cleanup(func() { _ = client.Close() })

	if err := client.SetDeadline(time.Now().Add(5 * longestAnswer)); err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(client, raw); err != nil {
		t.Fatal(err)
	}

	return client
}

func readInSmallParts(client io.Reader, slowly time.Duration) (count int64, err error) {
	const part = 64 << 10

	for end := (time.Time{}); end.IsZero() || time.Now().Before(end); time.Sleep(time.Second / 10) {
		read, err := io.CopyN(io.Discard, client, part)
		count += read

		if err != nil {
			return count, err
		}

		if end.IsZero() {
			end = time.Now().Add(slowly)
		}
	}

	rest, err := io.Copy(io.Discard, client)

	return count + rest, err
}

func compareTheReaders(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const (
		limit = 5 * time.Second
		line  = "ending a connection: the client did not read its answer within 5s\n"
	)

	allNotes := request("GET", "/authors/"+guest+"/notes", "")
	stream := request("GET", "/authors/"+guest+"/notes/stream", "")

	for _, p := range []*program{inGo, inRust} {
		p.start(t, "--rest-request-time-limit="+limit.String())

		unreadStream := askWithoutReading(t, p, stream)

		time.Sleep(limit)
		writeLargeNotes(t, p)

		silent := []io.Reader{
			askWithoutReading(t, p, allNotes),
			askWithoutReading(t, p, strings.Replace(allNotes, "Connection: close\r\n", "", 1)),
		}

		if count, err := readInSmallParts(askWithoutReading(t, p, allNotes), 3*limit); err != nil || count < lengthOfAllNotes {
			t.Errorf("%s gives a slow client %d bytes and the error %v, want all %d bytes", p.language, count, err, lengthOfAllNotes)
		}

		awaitTheLines(t, p, `\A(`+line+`){2}\z`)

		for _, client := range silent {
			if count, err := io.Copy(io.Discard, client); count >= lengthOfAllNotes || errors.Is(err, os.ErrDeadlineExceeded) {
				t.Errorf("%s gives a silent client %d bytes and the error %v, want an answer that is cut", p.language, count, err)
			}
		}

		const noteAfterThePause = "the stream is still open"

		events := bufio.NewReader(unreadStream)
		readTheKeptEvents(t, p, events)
		send(t, p.notes, request("POST", "/notes", `{"links":{},"tone":"calm","text":"`+noteAfterThePause+`"}`))
		awaitInEveryStream(t, []*bufio.Reader{events}, noteAfterThePause)
	}
}

func readTheKeptEvents(t *testing.T, p *program, events *bufio.Reader) {
	t.Helper()

	lastLargeNote := strconv.Itoa(countOfLargeNotes-1) + "aaa"

	for {
		line, err := events.ReadString('\n')
		if err != nil {
			t.Fatalf("%s gives an event stream that nobody read neither the last large note nor a reset: %v", p.language, err)
		}

		if strings.Contains(line, lastLargeNote) || strings.Contains(line, "event: reset") {
			return
		}
	}
}
