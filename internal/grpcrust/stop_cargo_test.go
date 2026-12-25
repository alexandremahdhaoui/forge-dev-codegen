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

package grpcrust_test

import (
	"bufio"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func TestTheProgramAnswersAnOpenCallAfterTheSignal(t *testing.T) {
	root := programtest.Copy(t, program)
	programtest.Build(t, root)
	target := t.TempDir()
	programtest.MustCargo(t, root, target, "build")

	command := exec.Command(filepath.Join(target, "debug", "ledger"))
	health := programtest.FreeAddress(t)
	command.Env = []string{"HOME=" + t.TempDir(), "LEDGER_HEALTH_ADDR=" + health}

	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = command.Process.Kill() })

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}

	url := "http://127.0.0.1:" + strings.TrimSpace(strings.TrimPrefix(line, "LISTENING_GRPC ")) + "/sample.ledger.v1.Ledger/List"
	body, message := io.Pipe()

	programtest.AwaitHealth(t, health, "/healthz", programtest.HealthyAnswer)
	programtest.AwaitHealth(t, health, "/readyz", programtest.HealthyAnswer)

	request, err := http.NewRequest(http.MethodPost, url, body)
	if err != nil {
		t.Fatal(err)
	}

	go func() {
		empty := make([]byte, 5)
		_, _ = message.Write(empty[:1])

		time.Sleep(time.Second)

		_ = command.Process.Signal(syscall.SIGTERM)

		time.Sleep(time.Second)

		_, _ = message.Write(empty[1:])
		_ = message.Close()
	}()

	request.Header.Set("Content-Type", "application/grpc")
	request.Header.Set("TE", "trailers")

	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)

	answer, err := (&http.Transport{Protocols: protocols}).RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = answer.Body.Close() }()

	if _, err := io.Copy(io.Discard, answer.Body); err != nil {
		t.Fatal(err)
	}

	if status := answer.Trailer.Get("Grpc-Status"); status != "0" {
		t.Errorf("the open call ends with the status %q", status)
	}

	if err := command.Wait(); err != nil {
		t.Error(err)
	}
}
