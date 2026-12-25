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

package cargotest

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func waitingTokens(t *testing.T, directory string) int {
	t.Helper()

	pipe, err := syscall.Open(filepath.Join(directory, "jobs"), syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = syscall.Close(pipe) }()

	tokens := make([]byte, 100)

	count, err := syscall.Read(pipe, tokens)
	if errors.Is(err, syscall.EAGAIN) {
		return 0
	}

	if err != nil {
		t.Fatal(err)
	}

	if _, err := syscall.Write(pipe, tokens[:count]); err != nil {
		t.Fatal(err)
	}

	return count
}

func TestAllTestProgramsOfOneStageShareOneTokenForEachCoreAndTheNextStageStartsWithAllOfThem(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()

	first, err := joinJobs(directory, 5)
	if err != nil {
		t.Fatal(err)
	}

	second, err := joinJobs(directory, 5)
	if err != nil {
		t.Fatal(err)
	}

	if count := waitingTokens(t, directory); count != 5 {
		t.Fatalf("two test programs share %d tokens, want 5", count)
	}

	killedCargoKeepsATokenOf(t, directory)

	if count := waitingTokens(t, directory); count != 4 {
		t.Fatalf("%d tokens wait after a cargo took one, want 4", count)
	}

	for tokens, want := range map[int]bool{4: true, 5: false} {
		if idle, err := first.stayUnused(tokens, 3*pause); err != nil || idle != want {
			t.Fatalf("%d of 4 tokens stay unused: %t, want %t: %v", tokens, idle, want, err)
		}
	}

	first.leave()
	second.leave()

	third, err := joinJobs(directory, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer third.leave()

	if count := waitingTokens(t, directory); count != 5 {
		t.Fatalf("the next stage starts with %d tokens, want 5", count)
	}
}

func TestTheTokensOfAKilledRunComeBackAsSoonAsNoCargoRuns(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()

	joined, err := joinJobs(directory, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer joined.leave()

	for range 3 {
		killedCargoKeepsATokenOf(t, directory)
	}

	running, err := os.OpenFile(filepath.Join(directory, "jobs.running"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}

	if err := syscall.Flock(int(running.Fd()), syscall.LOCK_SH); err != nil {
		t.Fatal(err)
	}

	if lost, err := joined.refill(5); lost != 0 || err != nil {
		t.Fatalf("%d tokens come back while a cargo runs, and it can still hold them: %v", lost, err)
	}

	if err := unlock(running); err != nil {
		t.Fatal(err)
	}

	for _, want := range []int{3, 0} {
		if lost, err := joined.refill(5); lost != want || err != nil {
			t.Fatalf("%d tokens come back, want %d: %v", lost, want, err)
		}

		if count := waitingTokens(t, directory); count != 5 {
			t.Fatalf("the pipe holds %d tokens, want 5", count)
		}
	}
}

func killedCargoKeepsATokenOf(t *testing.T, directory string) {
	t.Helper()

	pipe, err := syscall.Open(filepath.Join(directory, "jobs"), syscall.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := syscall.Read(pipe, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}

	if err := syscall.Close(pipe); err != nil {
		t.Fatal(err)
	}
}
