package cargotest

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func gateOf(t *testing.T, cores int, cargo string) (string, string) {
	t.Helper()

	directory := t.TempDir()
	real := filepath.Join(directory, "real-cargo")

	if err := os.WriteFile(real, []byte("#!/bin/bash\ncd "+directory+"\n"+cargo), 0o755); err != nil {
		t.Fatal(err)
	}

	joined, err := joinJobs(directory, cores)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(joined.leave)

	gate := filepath.Join(directory, "bin", "cargo")
	if err := writeProgram(gate, gateBefore(real, filepath.Join(directory, "jobs"))); err != nil {
		t.Fatal(err)
	}

	return directory, gate
}

func waitForTokens(t *testing.T, directory string, want int) {
	t.Helper()

	count := -1

	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(pause) {
		if count = waitingTokens(t, directory); count == want {
			return
		}
	}

	t.Fatalf("%d tokens came back, want %d", count, want)
}

func TestNeverMoreCargosRunThanTheMachineHasCoresAndEveryEndOfACargoGivesItsTokenBack(t *testing.T) {
	t.Parallel()

	directory, gate := gateOf(t, 2, `touch "running.$$"
ls running.* | wc -l >> counts
case $1 in
killed) kill -9 $$ ;;
fails) sleep 0.1; rm "running.$$"; exit 7 ;;
esac
sleep 0.1
rm "running.$$"
`)

	var group sync.WaitGroup

	for _, end := range []string{"passes", "fails", "passes", "fails", "passes", "fails"} {
		group.Go(func() {
			err := exec.Command(gate, end).Run()

			var exit *exec.ExitError
			if failed := errors.As(err, &exit) && exit.ExitCode() == 7; failed != (end == "fails") {
				t.Errorf("a cargo that %s ends with %v", end, err)
			}
		})
	}

	group.Wait()

	counts, err := os.ReadFile(filepath.Join(directory, "counts"))
	if err != nil {
		t.Fatal(err)
	}

	if strings.Count(string(counts), "\n") != 6 || strings.Trim(string(counts), "12\n") != "" {
		t.Fatalf("so many cargos ran at the same time, want at most 2:\n%s", counts)
	}

	waitForTokens(t, directory, 2)

	if err := exec.Command(gate, "killed").Run(); err == nil {
		t.Fatal("the killed cargo ended without an error")
	}

	waitForTokens(t, directory, 2)
}

func TestTheCompilerWrapperOfTheUserStillStartsEveryCompiler(t *testing.T) {
	directory := t.TempDir()
	user, wrapper := filepath.Join(directory, "user"), filepath.Join(directory, "wrapper")

	if err := os.WriteFile(user, []byte("#!/bin/bash\necho \"user starts $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv(wrapperOfTheUser, "")
	t.Setenv("CARGO_PRIMARY_PACKAGE", "")
	t.Setenv("OUT_DIR", "/place/debug/build/serde-1/out")
	t.Setenv("RUSTC_WRAPPER", user)

	for range 2 {
		if err := wrapRustc(wrapper); err != nil {
			t.Fatal(err)
		}
	}

	out, err := exec.Command(os.Getenv("RUSTC_WRAPPER"), "rustc", "--crate-name", "serde").CombinedOutput()
	if want := "user starts rustc --crate-name serde --remap-path-prefix /place/debug=/build\n"; err != nil || string(out) != want {
		t.Fatalf("the wrapper says %q, want %q: %v", out, want, err)
	}
}

func TestACargoThatStartsAnotherCargoNeverWaitsForItself(t *testing.T) {
	t.Parallel()

	directory, gate := gateOf(t, 1, `[ "$1" = inner ] && echo reached && exit
bin/cargo inner
`)

	ended := make(chan string, 1)
	outer := exec.Command(gate, "outer")

	go func() {
		out, _ := outer.CombinedOutput()
		ended <- string(out)
	}()

	select {
	case out := <-ended:
		if out != "reached\n" {
			t.Fatalf("the inner cargo said %q", out)
		}
	case <-time.After(20 * time.Second):
		_ = outer.Process.Kill()

		t.Fatal("the inner cargo waits for the token of the outer one")
	}

	waitForTokens(t, directory, 1)
}

func TestACargoThatStillWaitsForATokenEndsAfterItsTestProgramWasKilled(t *testing.T) {
	t.Parallel()

	directory, gate := gateOf(t, 0, "touch started\n")

	parent := exec.Command("bash", "-c", `"$0" & echo $! > waiting; wait`, gate)
	parent.Dir = directory

	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}

	waiting := filepath.Join(directory, "waiting")
	number := 0

	for deadline := time.Now().Add(20 * time.Second); number == 0 && time.Now().Before(deadline); time.Sleep(pause) {
		content, _ := os.ReadFile(waiting)
		number, _ = strconv.Atoi(strings.TrimSpace(string(content)))
	}

	if err := parent.Process.Kill(); err != nil {
		t.Fatal(err)
	}

	_ = parent.Wait()

	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(pause) {
		if errors.Is(syscall.Kill(number, 0), syscall.ESRCH) {
			return
		}
	}

	t.Fatalf("the process %d still waits for a token", number)
}
