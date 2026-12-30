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

package udprust_test

import (
	"bufio"
	"net"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/udprust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/weavertest"
)

func checkTheMeasurements(t *testing.T, root, binary string) {
	t.Helper()

	const secret = "only-for-this-test"

	weaver := weavertest.Start(t, programtest.Read(t, root, observability.CatalogFile))

	server := exec.Command(binary)
	server.Env = []string{
		"HOME=" + t.TempDir(),
		"ARENA_HEALTH_ADDR=" + programtest.FreeAddress(t),
		"ARENA_OBSERVABILITY=observability_collector",
		"ARENA_OBSERVABILITY_COLLECTOR_URL=" + weaver.URL,
		"ARENA_ENTRY_VERIFIER_SECRET_GREETING=welcome",
		"ARENA_ENTRY_VERIFIER_SECRET_SECRET=" + secret,
	}

	var stderr strings.Builder

	server.Stderr = &stderr

	stdout, err := server.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := server.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = server.Process.Kill() })

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}

	peer, err := net.Dial("udp", "127.0.0.1:"+strings.TrimSpace(strings.TrimPrefix(line, "LISTENING_UDP ")))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = peer.Close() }()

	hello := append([]byte("UUID0123456789abcdef"), 1, udprust.FunctionHash("sample.arena.v1.Arena/Hello"))
	hello = append(protowire.AppendTag(hello, 1, protowire.BytesType), byte(len(secret)))

	for _, datagram := range [][]byte{hello[:len(hello)-1], append(hello, secret...)} {
		if _, err := peer.Write(datagram); err != nil {
			t.Fatal(err)
		}
	}

	if err := peer.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}

	answer := make([]byte, 600)
	if length, err := peer.Read(answer); err != nil || !strings.Contains(string(answer[:length]), "welcome") {
		t.Fatalf("the hello gets the answer %q and the error %v", answer[:length], err)
	}

	if err := server.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	if err := server.Wait(); err != nil {
		t.Error(err)
	}

	lines := programtest.LogLines(t, stderr.String())
	if len(lines) != 1 || !strings.HasPrefix(lines[0].Body, "dropping datagrams from 127.0.0.1:") || lines[0].SeverityText != "WARN" ||
		len(lines[0].TraceID) != 32 || lines[0].Text("operation") != "Hello" || len(lines[0].Text("request.id")) != 16 {
		t.Errorf("a broken hello gives not exactly one line with its ids\n%s", stderr.String())
	}

	session := programtest.LinesAboutTheUse(t, stderr.String())
	if len(session) != 2 || session[0].Body != "session started" || session[1].Body != "session ended" || session[0].TraceID != session[1].TraceID ||
		len(session[0].TraceID) != 32 || session[1].DurationMs == nil || session[1].Attributes["messages"] != 1.0 {
		t.Errorf("a session gives not one line at its start and one at its end\n%s", stderr.String())
	}

	for _, fault := range weaver.Faults(t, "udp.server.message.duration", "udp.server.sessions") {
		t.Error(fault)
	}
}
