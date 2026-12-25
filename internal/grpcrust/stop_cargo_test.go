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
	"bytes"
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
	programtest.Change(t, root, "src/controller/account_controller.rs",
		"fn list(&self) -> Result<Vec<Account>, ControllerError> {",
		"fn list(&self) -> Result<Vec<Account>, ControllerError> {\n        std::thread::sleep(std::time::Duration::from_secs(2));\n")
	programtest.Build(t, root)
	target := t.TempDir()
	programtest.MustCargo(t, root, target, "build")

	command := exec.Command(filepath.Join(target, "debug", "ledger"))
	command.Env = []string{"HOME=" + t.TempDir()}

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

	time.AfterFunc(time.Second, func() { _ = command.Process.Signal(syscall.SIGTERM) })

	emptyMessage := bytes.NewReader(make([]byte, 5))
	url := "http://127.0.0.1:" + strings.TrimSpace(strings.TrimPrefix(line, "LISTENING_GRPC ")) + "/sample.ledger.v1.Ledger/List"

	request, err := http.NewRequest(http.MethodPost, url, emptyMessage)
	if err != nil {
		t.Fatal(err)
	}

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
