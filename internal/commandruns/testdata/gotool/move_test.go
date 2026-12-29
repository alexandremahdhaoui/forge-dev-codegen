package runs_test

import (
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
