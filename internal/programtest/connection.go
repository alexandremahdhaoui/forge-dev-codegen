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
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

const (
	openProcess        = 434
	copyFileOfProcess  = 438
	tcpUserTimeout     = 18
	tcpIdleTime        = 4
	tcpPause           = 5
	tcpProbes          = 6
	NoLimit            = time.Duration(0)
	pauseBetweenLooks  = 20 * time.Millisecond
	longestWaitForCall = 20 * time.Second
)

func SilentServer(t *testing.T) string {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = listener.Close() })

	return listener.Addr().String()
}

func LimitOfTheConnection(t *testing.T, process int, server string) time.Duration {
	t.Helper()

	_, port, err := net.SplitHostPort(server)
	if err != nil {
		t.Fatal(err)
	}

	handle, _, failure := syscall.Syscall(openProcess, uintptr(process), 0, 0)
	if failure != 0 {
		t.Fatalf("opening the process %d: %v", process, failure)
	}

	defer func() { _ = syscall.Close(int(handle)) }()

	for end := time.Now().Add(longestWaitForCall); time.Now().Before(end); time.Sleep(pauseBetweenLooks) {
		files, err := os.ReadDir(filepath.Join("/proc", strconv.Itoa(process), "fd"))
		if err != nil {
			t.Fatal(err)
		}

		for _, file := range files {
			number, err := strconv.Atoi(file.Name())
			if err != nil {
				t.Fatal(err)
			}

			socket, _, failure := syscall.Syscall(copyFileOfProcess, handle, uintptr(number), 0)
			if failure == syscall.EBADF {
				continue
			}

			if failure != 0 {
				t.Fatalf("copying the file %d of the process %d: %v", number, process, failure)
			}

			limit, isFound := limitOf(t, int(socket), port)
			_ = syscall.Close(int(socket))

			if isFound {
				return limit
			}
		}
	}

	t.Fatalf("the process %d opens no connection to %s", process, server)

	return NoLimit
}

func limitOf(t *testing.T, socket int, port string) (time.Duration, bool) {
	t.Helper()

	peer, err := syscall.Getpeername(socket)
	if err != nil {
		return NoLimit, false
	}

	if to, isIPv4 := peer.(*syscall.SockaddrInet4); !isIPv4 || strconv.Itoa(to.Port) != port {
		return NoLimit, false
	}

	option := func(level, name int) time.Duration {
		value, err := syscall.GetsockoptInt(socket, level, name)
		if err != nil {
			t.Fatal(err)
		}

		return time.Duration(value)
	}

	if unanswered := option(syscall.IPPROTO_TCP, tcpUserTimeout); unanswered > 0 {
		return unanswered * time.Millisecond, true
	}

	if option(syscall.SOL_SOCKET, syscall.SO_KEEPALIVE) == 0 {
		return NoLimit, true
	}

	idle, pause := option(syscall.IPPROTO_TCP, tcpIdleTime), option(syscall.IPPROTO_TCP, tcpPause)

	return (idle + pause*option(syscall.IPPROTO_TCP, tcpProbes)) * time.Second, true
}
