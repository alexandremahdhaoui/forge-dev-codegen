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
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const hostsWithThreeAddresses = "::1 localhost\n127.0.0.1 localhost\n127.0.0.2 localhost\n"

func (s Server) CheckTheAddressOfLocalhost(t *testing.T) {
	t.Helper()

	directory, start := t.TempDir(), s.Command
	Write(t, directory, "hosts", hostsWithThreeAddresses)

	s.Command = func() *exec.Cmd {
		sandbox := exec.Command("bwrap", append([]string{"--die-with-parent", "--dev-bind", "/", "/", "--ro-bind", filepath.Join(directory, "hosts"), "/etc/hosts"}, start().Args...)...)
		sandbox.Env = []string{s.Prefix + "_ADDR=localhost:0"}

		return sandbox
	}

	running, output, complaints := s.launch(t, FreeAddress(t))

	announced, err := output.ReadString('\n')
	if err != nil {
		_ = running.Wait()

		t.Fatalf("the server on localhost announces nothing: %v\n%s", err, complaints)
	}

	port := strings.TrimSpace(strings.TrimPrefix(announced, "LISTENING "))

	for host, isRight := range map[string]bool{"127.0.0.1": true, "127.0.0.2": false, "::1": false} {
		client, err := net.Dial("tcp", net.JoinHostPort(host, port))
		if err == nil {
			_ = client.Close()
		}

		if isOpen := err == nil; isOpen != isRight {
			t.Errorf("a server on localhost with the addresses ::1, 127.0.0.1 and 127.0.0.2 opens %s: %t, want %t", host, isOpen, isRight)
		}
	}

	_ = running.Process.Kill()
	_ = running.Wait()

	if printed, want := BodiesOf(t, complaints.String()), "listening on 127.0.0.1:"+port+"\n"; printed != want {
		t.Errorf("a server on localhost prints the lines\n%swant\n%s", printed, want)
	}
}
