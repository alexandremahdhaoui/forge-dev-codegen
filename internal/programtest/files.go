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
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	HighestMemory        = "VmHWM:"
	TimeWithoutAFreeFile = 3 * time.Second

	clientsWithoutAFile = 20
	firstFieldAfterName = 3
	fieldOfUserTime     = 14
	fieldOfSystemTime   = 15
	ticksPerSecond      = 100
)

func Megabytes(t *testing.T, process int, kind string) int {
	t.Helper()

	status, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(process), "status"))
	if err != nil {
		t.Fatal(err)
	}

	_, rest, _ := strings.Cut(string(status), kind)
	number, _, _ := strings.Cut(strings.TrimSpace(rest), " ")

	kilobytes, err := strconv.Atoi(number)
	if err != nil {
		t.Fatalf("the process %d has no number after %s: %v", process, kind, err)
	}

	return kilobytes / 1024
}

func CPUWithoutAFreeFile(t *testing.T, process int, addresses ...string) time.Duration {
	t.Helper()

	files, err := os.ReadDir(filepath.Join("/proc", strconv.Itoa(process), "fd"))
	if err != nil {
		t.Fatal(err)
	}

	highest := 0

	for _, file := range files {
		number, err := strconv.Atoi(file.Name())
		if err != nil {
			t.Fatal(err)
		}

		highest = max(highest, number)
	}

	if out, err := exec.Command("prlimit", "--pid", strconv.Itoa(process), fmt.Sprintf("--nofile=%d", highest+1)).CombinedOutput(); err != nil {
		t.Fatalf("limiting the open files: %v\n%s", err, out)
	}

	for _, address := range addresses {
		for range clientsWithoutAFile {
			client, err := net.Dial("tcp", address)
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = client.Close() })
		}
	}

	before := cpuOf(t, process)

	time.Sleep(TimeWithoutAFreeFile)

	return cpuOf(t, process) - before
}

func cpuOf(t *testing.T, process int) time.Duration {
	t.Helper()

	status, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(process), "stat"))
	if err != nil {
		t.Fatal(err)
	}

	_, afterName, _ := strings.Cut(string(status), ") ")
	fields := strings.Fields(afterName)
	ticks := 0

	for _, field := range []int{fieldOfUserTime, fieldOfSystemTime} {
		count, err := strconv.Atoi(fields[field-firstFieldAfterName])
		if err != nil {
			t.Fatal(err)
		}

		ticks += count
	}

	return time.Duration(ticks) * time.Second / ticksPerSecond
}
