package runs_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"example.org/runs/internal/adapter/runadapter"
	"example.org/runs/internal/types/runtypes"
)

const (
	branchIsMoved = "two\none"

	twoBranches = `git init --quiet --initial-branch main "$1" && cd "$1" &&
		git config user.name Sample && git config user.email sample@example.org &&
		printf one > file && printf old > removed && git add . && git commit --quiet --message one &&
		git branch next && git worktree add --quiet ../other next && cd ../other &&
		printf two > file && rm removed && printf run > script && chmod 0755 script &&
		git add --all && git commit --quiet --message two &&
		cd "$1" && printf staged > staged && git add staged && rm staged`
)

type repository struct {
	sandbox

	path string
}

func newRepository(t *testing.T) repository {
	t.Helper()

	s := newSandbox(t)
	r := repository{sandbox: s, path: filepath.Join(filepath.Dir(s.home), "repository")}

	if out, err := exec.Command("sh", "-c", twoBranches, "sh", r.path).CombinedOutput(); err != nil {
		t.Fatalf("making the repository: %v\n%s", err, out)
	}

	return r
}

func (r repository) git(arguments ...string) string {
	r.t.Helper()

	out, err := exec.Command("git", append([]string{"--no-optional-locks", "-C", r.path}, arguments...)...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %s: %v\n%s", arguments, err, out)
	}

	return strings.TrimSpace(string(out))
}

func (r repository) move(variables ...string) (string, error) {
	return r.start(apply, append(variables, "REPOSITORY="+r.path)...)
}

func (r repository) everything() map[string]string {
	r.t.Helper()

	files := r.sandbox.snapshot()
	for name, content := range snapshot(r.t, r.path) {
		files["repository"+name] = content
	}

	maps.DeleteFunc(files, func(name, _ string) bool { return name == "repository" || strings.HasPrefix(name, "repository/.git") })

	files["log"] = r.git("log", "--format=%s", "main")
	files["status"] = r.git("status", "--porcelain")
	files["index"] = r.git("ls-files", "--stage")

	return files
}

func movedRepository(t *testing.T) (before, after map[string]string, steps []string, commit int) {
	t.Helper()

	r := newRepository(t)
	before = r.everything()

	out, err := r.move("TRACE=1")
	if err != nil {
		t.Fatalf("moving the branch: %v\n%s", err, out)
	}

	after = r.everything()
	if after["log"] != branchIsMoved || after["status"] != "" {
		t.Fatalf("the branch is not moved: %q\n%s", after, out)
	}

	steps = stepsOf(out)
	commit = 1 + slices.IndexFunc(steps, func(step string) bool {
		return strings.HasPrefix(step, commitStart) && strings.HasSuffix(step, commitEnd)
	})

	return before, after, steps, commit
}

func TestAKillOrAFailureAtEachStepNeverSeparatesTheBranchTheIndexAndTheFiles(t *testing.T) {
	before, after, steps, commit := movedRepository(t)

	for _, ending := range []string{"KILL_AT", "FAIL_AT"} {
		t.Run(ending, func(t *testing.T) {
			eachStep(t, len(steps), func(t *testing.T, step int) {
				r := newRepository(t)
				if out, err := r.move(fmt.Sprintf("%s=%d", ending, step)); err == nil {
					t.Fatalf("the run did not stop\n%s", out)
				}

				r.recover()
				r.hasNoRunLeft()

				want := before
				if step > commit {
					want = after
				}

				if found := r.everything(); !maps.Equal(found, want) {
					t.Fatalf("after %s the repository is\n%q, want\n%q", steps[step-1], found, want)
				}

				if step > commit {
					return
				}

				if out, err := r.move(); err != nil {
					t.Fatalf("the second run fails: %v\n%s", err, out)
				}

				if found := r.everything(); !maps.Equal(found, after) {
					t.Errorf("the second run gives\n%q, want\n%q", found, after)
				}
			})
		})
	}
}

func TestACancelWhileGitMovesTheBranchOrTheIndexBringsEverythingBack(t *testing.T) {
	const slowGit = `#!/bin/sh
case " $* " in *" $SLOW_COMMAND "*) if mkdir "$MARKER" 2> /dev/null; then sleep 2; fi ;; esac
exec git "$@"
`

	for _, command := range []string{"update-ref", "read-tree"} {
		t.Run(command, func(t *testing.T) {
			r := newRepository(t)
			before := r.everything()
			program, marker := filepath.Join(t.TempDir(), "git"), filepath.Join(t.TempDir(), "marker")

			if err := os.WriteFile(program, []byte(slowGit), 0o700); err != nil {
				t.Fatal(err)
			}

			changes := runtypes.NewSampleChanges(runtypes.SampleSettings{DataDir: filepath.Dir(r.path), Git: program})
			changes.GitMoveBranchInDataDir(runtypes.GitMoveBranch{Path: "repository", From: "HEAD", To: "next", Message: "move"})

			run := runadapter.New(r.state)
			defer run.Release()

			checked, err := run.Check(t.Context(), changes.List())
			if err != nil {
				t.Fatal(err)
			}

			t.Setenv("SLOW_COMMAND", command)
			t.Setenv("MARKER", marker)

			canceled, cancel := context.WithCancel(t.Context())
			defer cancel()

			go func() {
				for canceled.Err() == nil {
					if _, err := os.Stat(marker); err == nil {
						cancel()
					}

					time.Sleep(time.Millisecond)
				}
			}()

			var stopped *runadapter.RunError
			if _, err := checked.Perform(canceled); !errors.As(err, &stopped) || !stopped.IsUndone {
				t.Errorf("a canceled move gives %v", err)
			}

			if _, err := os.Stat(marker); err != nil {
				t.Errorf("git %s never started: %v", command, err)
			}

			r.hasNoRunLeft()

			if after := r.everything(); !maps.Equal(before, after) {
				t.Errorf("the canceled move leaves %q, want %q", after, before)
			}
		})
	}
}

func gitBehindAGate(t *testing.T, command string) (program, gate, slow string) {
	t.Helper()

	const script = `#!/bin/sh
case "${GIT_INDEX_FILE-real} $* " in "real "*" $SLOW_COMMAND "*)
	mkdir "$GATE" 2> /dev/null
	until [ -e "$GATE/open" ] || [ ! -e "$0" ]; do sleep 0.01; done ;;
esac
exec git "$@"
`

	program, gate = filepath.Join(t.TempDir(), "git"), filepath.Join(t.TempDir(), "gate")
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	return "GIT_PROGRAM=" + program, gate, "SLOW_COMMAND=" + command
}

func TestGitThatOutlivesAKilledRunOrAKilledRecoveryBlocksTheNextStartUntilItEnds(t *testing.T) {
	_, _, _, commit := movedRepository(t)

	for action, commands := range map[string][]string{
		apply:     {"symbolic-ref", "update-ref", "read-tree"},
		"recover": {"update-ref", "read-tree"},
	} {
		for _, command := range commands {
			t.Run(action+" "+command, func(t *testing.T) {
				r := newRepository(t)
				before := r.everything()
				program, gate, slow := gitBehindAGate(t, command)

				if action == "recover" {
					if out, err := r.move(program, fmt.Sprint("KILL_AT=", commit)); err == nil {
						t.Fatalf("the run did not stop\n%s", out)
					}
				}

				r.killWhileAProgramWaits(action, gate, program, slow, "GATE="+gate, "REPOSITORY="+r.path)
				r.theNextStartWaitsForTheProgram(gate, r.everything)
				r.hasNoRunLeft()

				if after := r.everything(); !maps.Equal(before, after) {
					t.Errorf("the recovery leaves\n%q, want\n%q", after, before)
				}
			})
		}
	}
}

func TestATextThatTheLogCannotKeepIsRefusedBeforeAnyChange(t *testing.T) {
	r := newRepository(t)
	before := r.everything()
	program := filepath.Join(t.TempDir(), "git\xff")

	if err := os.WriteFile(program, []byte("#!/bin/sh\nexec git \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	for name, test := range map[string]struct{ program, message string }{
		"the message": {"git", "bad\xff"},
		"the program": {program, "move"},
	} {
		t.Run(name, func(t *testing.T) {
			changes := runtypes.NewSampleChanges(runtypes.SampleSettings{DataDir: filepath.Dir(r.path), Git: test.program})
			changes.GitMoveBranchInDataDir(runtypes.GitMoveBranch{Path: "repository", From: "HEAD", To: "next", Message: test.message})

			run := runadapter.New(r.state)
			defer run.Release()

			const want = "refs/heads/main in "
			if _, err := run.Check(t.Context(), changes.List()); err == nil || !strings.HasPrefix(err.Error(), "refusing the changes: a text for the change of "+want) {
				t.Errorf("the check gives %v", err)
			}
		})
	}

	if after := r.everything(); !maps.Equal(before, after) {
		t.Errorf("the refused run changed the repository: %q", after)
	}
}

func TestOneCloneWithTwoPathsIsRefusedAndTwoWorktreesOfOneCloneMoveTogether(t *testing.T) {
	r := newRepository(t)
	directory := filepath.Dir(r.path)
	before := r.everything()

	if err := os.Symlink(r.path, filepath.Join(directory, "second")); err != nil {
		t.Fatal(err)
	}

	check := func(second string) error {
		changes := runtypes.NewSampleChanges(runtypes.SampleSettings{DataDir: directory, Git: "git"})
		for _, path := range []string{"repository", second} {
			changes.GitMoveBranchInDataDir(runtypes.GitMoveBranch{Path: path, From: "HEAD", To: "next", Message: "move"})
		}

		run := runadapter.New(r.state)
		defer run.Release()

		_, err := run.Check(t.Context(), changes.List())

		return err
	}

	const want = "refusing the changes: repository and second are the same clone, and a run moves a branch only once"
	if err := check("second"); err == nil || err.Error() != want {
		t.Errorf("one clone with two paths gives %v, want %s", err, want)
	}

	if after := r.everything(); !maps.Equal(before, after) {
		t.Errorf("the refused run changed the repository: %q", after)
	}

	r.git("worktree", "add", "--quiet", "-b", "third", filepath.Join(directory, "third"))

	if err := check("third"); err != nil {
		t.Errorf("two worktrees of one clone give %v", err)
	}
}

func TestACommitThatAPersonMakesAfterAKillIsNeverRemoved(t *testing.T) {
	_, _, steps, commit := movedRepository(t)

	eachStep(t, commit, func(t *testing.T, step int) {
		r := newRepository(t)
		if out, err := r.move(fmt.Sprint("KILL_AT=", step)); err == nil {
			t.Fatalf("the run did not stop\n%s", out)
		}

		r.git("commit", "--quiet", "--allow-empty", "--message", "by hand")
		head := r.git("rev-parse", "HEAD")
		out := r.recover()

		if found := r.git("rev-parse", "HEAD"); found != head {
			t.Errorf("after %s the commit of the person is lost\n%s", steps[step-1], out)
		}

		if strings.Contains(r.git("log", "--format=%s"), branchIsMoved) && !strings.Contains(out, "refs/heads/main in ") {
			t.Errorf("after %s the branch stays and the output does not say so\n%s", steps[step-1], out)
		}
	})
}
