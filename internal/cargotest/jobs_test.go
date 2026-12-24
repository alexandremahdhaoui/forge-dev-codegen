package cargotest

import (
	"errors"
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
