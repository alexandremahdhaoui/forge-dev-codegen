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
	"context"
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

const patienceOfATest = time.Minute

func gateOf(t *testing.T, cores int, cargo string) (string, string) {
	t.Helper()

	directory := t.TempDir()
	real := filepath.Join(directory, "real-cargo")

	if err := writeProgram(real, "#!/bin/bash\ncd "+directory+"\n"+cargo); err != nil {
		t.Fatal(err)
	}

	joined, err := joinJobs(directory, cores)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(joined.leave)

	gate := filepath.Join(directory, "bin", "cargo")
	if err := writeProgram(gate, gateBefore(real, directory)); err != nil {
		t.Fatal(err)
	}

	return directory, gate
}

func waitForTokens(t *testing.T, directory string, want int) {
	t.Helper()

	count := -1

	for deadline := time.Now().Add(patienceOfATest); time.Now().Before(deadline); time.Sleep(pause) {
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

func TestATestProgramThatAnotherTestProgramStartsStillReachesTheRealCargoAndTheRealRustc(t *testing.T) {
	t.Parallel()

	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	real, gates := filepath.Join(root, "real"), filepath.Join(root, filepath.FromSlash(placeOfTheGates))

	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module stage\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"cargo", "rustc"} {
		if err := writeProgram(filepath.Join(real, name), "#!/bin/bash\necho the real "+name+"\n"); err != nil {
			t.Fatal(err)
		}
	}

	joins := func(path ...string) (string, error) {
		test := exec.Command(program, "-test.run=^$")
		test.Dir = root
		test.Env = []string{"PATH=" + strings.Join(path, string(os.PathListSeparator))}
		out, err := test.CombinedOutput()

		return string(out), err
	}

	for _, path := range [][]string{{real}, {gates, real}, {gates, gates, real}} {
		if out, err := joins(path...); err != nil {
			t.Fatalf("a test program with the PATH %v ends with %v\n%s", path, err, out)
		}

		for _, name := range []string{"cargo", "rustc"} {
			ends, stop := context.WithTimeout(t.Context(), patienceOfATest)
			gate := exec.CommandContext(ends, filepath.Join(gates, name))
			gate.Env = append(os.Environ(), "TEST_HOLDS_A_JOB=1")

			out, err := gate.CombinedOutput()

			stop()

			if want := "the real " + name + "\n"; err != nil || string(out) != want {
				t.Fatalf("after a test program with the PATH %v, %s says %q, want %q: %v", path, name, out, want, err)
			}
		}
	}

	const want = "finding cargo: PATH holds only a program of a test stage, which starts another cargo, add the directory of the real cargo to PATH"

	if out, err := joins(gates); err == nil || !strings.Contains(out, want) {
		t.Fatalf("a test program without the real cargo ends with %v, want %q\n%s", err, want, out)
	}
}

func TestTheCompilerWrapperOfTheUserStillStartsEveryCompiler(t *testing.T) {
	directory := t.TempDir()
	user, wrapper := filepath.Join(directory, "user"), filepath.Join(directory, "wrapper")
	wrapperOfAnotherRepository := filepath.Join(directory, "another", "wrapper")

	if err := os.WriteFile(user, []byte("#!/bin/bash\necho \"user starts $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv(wrapperOfTheUser, "")
	t.Setenv("CARGO_PRIMARY_PACKAGE", "")
	t.Setenv("OUT_DIR", "/place/debug/build/serde-1/out")
	t.Setenv("RUSTC_WRAPPER", user)

	for _, place := range []string{wrapper, wrapper, wrapperOfAnotherRepository} {
		if err := wrapRustc(place); err != nil {
			t.Fatal(err)
		}
	}

	ends, stop := context.WithTimeout(t.Context(), patienceOfATest)
	defer stop()

	out, err := exec.CommandContext(ends, os.Getenv("RUSTC_WRAPPER"), "rustc", "--crate-name", "serde").CombinedOutput()
	if want := "user starts rustc --crate-name serde --remap-path-prefix /place/debug=/build\n"; err != nil || string(out) != want {
		t.Fatalf("the wrapper says %q, want %q: %v", out, want, err)
	}
}

func TestTheCompilerWrapperNotesTheLibrariesOfTheTestedCrateAlsoWhenTheCompilerFails(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	wrapper, area := filepath.Join(directory, "wrapper"), filepath.Join(directory, "build", "cargo-tests", "place", "debug")

	if err := errors.Join(writeProgram(wrapper, rustcWithoutThePlace), os.MkdirAll(filepath.Join(area, "deps"), 0o755)); err != nil {
		t.Fatal(err)
	}

	compile := func(primary, place, library string) {
		command := exec.Command(wrapper, "bash", "-c", "exit 7", "rustc", "--out-dir", filepath.Join(area, place),
			"--extern", "near="+filepath.Join(area, "deps", library), "--extern", "proc_macro", "-L", "dependency="+filepath.Join(area, "deps"))
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "CARGO_PRIMARY_PACKAGE=" + primary}

		if out, _ := command.CombinedOutput(); command.ProcessState.ExitCode() != 7 {
			t.Fatalf("the wrapper hides the end of the compiler: %s\n%s", command.ProcessState, out)
		}
	}

	compile("1", "deps", "libnear-0000000000000001.rmeta")
	compile("1", "examples", "libmacros-0000000000000002.so")
	compile("1", "build/sample-0000000000000009", "libcc-0000000000000004.rlib")
	compile("1", "build/sample/0000000000000009/out", "libfar-0000000000000005.rmeta")
	compile("", "deps", "liblost-0000000000000003.rlib")

	noted, err := os.ReadFile(filepath.Join(area, librariesOfTheCrate))
	if want := "libnear-0000000000000001.rmeta\nlibmacros-0000000000000002.so\nlibcc-0000000000000004.rlib\nlibfar-0000000000000005.rmeta\n"; err != nil || string(noted) != want {
		t.Fatalf("the wrapper notes %q, want %q: %v", noted, want, err)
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
	case <-time.After(patienceOfATest):
		_ = outer.Process.Kill()

		t.Fatal("the inner cargo waits for the token of the outer one")
	}

	waitForTokens(t, directory, 1)
}

func TestEveryProcessOfACargoEndsAfterItsTestProgramWasKilled(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		cores   int
		process string
	}{
		"a cargo that waits for a token":     {0, "waiting"},
		"a cargo that runs":                  {1, "waiting"},
		"a program that a test of it starts": {1, "started"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			directory, gate := gateOf(t, test.cores, "bash -c 'sleep 300 & echo $! > started; wait'\nexit\n")

			parent := exec.Command("bash", "-c", `"$0" & echo $! > waiting; wait`, gate)
			parent.Dir = directory

			if err := parent.Start(); err != nil {
				t.Fatal(err)
			}

			number := 0

			for deadline := time.Now().Add(patienceOfATest); number == 0 && time.Now().Before(deadline); time.Sleep(pause) {
				content, _ := os.ReadFile(filepath.Join(directory, test.process))
				number, _ = strconv.Atoi(strings.TrimSpace(string(content)))
			}

			if number == 0 {
				t.Fatal("no process started")
			}

			if err := parent.Process.Kill(); err != nil {
				t.Fatal(err)
			}

			_ = parent.Wait()

			for deadline := time.Now().Add(patienceOfATest); time.Now().Before(deadline); time.Sleep(pause) {
				if errors.Is(syscall.Kill(number, 0), syscall.ESRCH) {
					return
				}
			}

			t.Fatalf("the process %d still runs", number)
		})
	}
}

func TestTheTokenOfARunningCargoIsNeverTakenForALostOne(t *testing.T) {
	t.Parallel()

	directory, gate := gateOf(t, 1, "touch started\nread -r\n")

	cargo := exec.Command(gate)

	input, err := cargo.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := cargo.Start(); err != nil {
		t.Fatal(err)
	}

	started := filepath.Join(directory, "started")
	for deadline := time.Now().Add(patienceOfATest); time.Now().Before(deadline); time.Sleep(pause) {
		if _, err := os.Stat(started); err == nil {
			break
		}
	}

	second, err := joinJobs(directory, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer second.leave()

	if count := waitingTokens(t, directory); count != 0 {
		t.Errorf("%d tokens wait while a cargo holds the only one", count)
	}

	if _, err := input.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}

	if err := cargo.Wait(); err != nil {
		t.Fatal(err)
	}

	waitForTokens(t, directory, 1)
}

func TestACargoNeverStartsWithATokenFromBeforeTheLastRefill(t *testing.T) {
	t.Parallel()

	directory, gate := gateOf(t, 1, "touch started\n")
	started := filepath.Join(directory, "started")

	pipe, err := os.OpenFile(filepath.Join(directory, "jobs"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pipe.Close() }()

	valid := make([]byte, 1)
	if _, err := pipe.Read(valid); err != nil {
		t.Fatal(err)
	}

	if _, err := pipe.WriteString("?"); err != nil {
		t.Fatal(err)
	}

	cargo := exec.Command(gate)
	if err := cargo.Start(); err != nil {
		t.Fatal(err)
	}

	waitForTokens(t, directory, 0)
	time.Sleep(50 * pause)

	if _, err := os.Stat(started); err == nil {
		t.Fatal("a cargo starts with a token that a refill has replaced already")
	}

	if _, err := pipe.Write(valid); err != nil {
		t.Fatal(err)
	}

	if err := cargo.Wait(); err != nil {
		t.Fatal(err)
	}
}
