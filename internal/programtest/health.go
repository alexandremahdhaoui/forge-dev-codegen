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

package programtest

import (
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"testing"
	"time"
)

const (
	pauseBetweenQuestions = 20 * time.Millisecond
	longestWait           = time.Minute

	firstPortOfTheTests = 20000
	portsOfTheTests     = 12000
	triesForAFreePort   = 100
)

func FreeAddress(t *testing.T) string {
	t.Helper()

	for range triesForAFreePort {
		address := fmt.Sprintf("127.0.0.1:%d", firstPortOfTheTests+rand.IntN(portsOfTheTests))

		if listener, err := net.Listen("tcp", address); err == nil {
			_ = listener.Close()

			return address
		}
	}

	t.Fatalf("no port from %d to %d is free", firstPortOfTheTests, firstPortOfTheTests+portsOfTheTests-1)

	return ""
}

func Health(address, path string) string {
	answer, err := (&http.Client{Timeout: longestWait}).Get("http://" + address + path)
	if err != nil {
		return ""
	}

	defer func() { _ = answer.Body.Close() }()

	text, err := io.ReadAll(answer.Body)
	if err != nil {
		return err.Error()
	}

	return answer.Status + ": " + string(text)
}

func AwaitHealth(t *testing.T, address, path, want string) {
	t.Helper()

	got := ""

	for end := time.Now().Add(longestWait); time.Now().Before(end); time.Sleep(pauseBetweenQuestions) {
		if got = Health(address, path); got == want {
			return
		}
	}

	t.Errorf("%s answers %q, want %q", path, got, want)
}

func FirstHealth(t *testing.T, address, path string) string {
	t.Helper()

	for end := time.Now().Add(longestWait); time.Now().Before(end); time.Sleep(pauseBetweenQuestions) {
		if got := Health(address, path); got != "" {
			return got
		}
	}

	t.Fatalf("nobody answers %s on %s", path, address)

	return ""
}
