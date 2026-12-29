package runs_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"example.org/runs/internal/adapter/runadapter"
	"example.org/runs/internal/types/runtypes"
)

const (
	fileOfTheClone = "code/copy/deep/file"
	contentCloned  = "cloned"
)

func remoteRepository(t *testing.T) string {
	t.Helper()

	remote := filepath.Join(t.TempDir(), "remote")
	script := `git init --quiet --initial-branch main "$1" && mkdir "$1/deep" && printf cloned > "$1/deep/file" && git -C "$1" add . &&
		git -C "$1" -c user.name=Sample -c user.email=sample@example.org commit --quiet --message one`

	if out, err := exec.Command("sh", "-c", script, "sh", remote).CombinedOutput(); err != nil {
		t.Fatalf("making the remote repository: %v\n%s", err, out)
	}

	return remote
}

func (s sandbox) cloneAndOthers() (clone string, others map[string]string) {
	s.t.Helper()

	others = s.snapshot()
	hasClone := false

	for name := range others {
		if strings.Contains(name, ".sample-tool-") {
			s.t.Errorf("the hidden file %s is still there", name)
		}

		hasClone = hasClone || strings.HasPrefix(name, "/code")
	}

	maps.DeleteFunc(others, func(name, _ string) bool { return strings.HasPrefix(name, "/code") })

	content, err := os.ReadFile(filepath.Join(s.home, fileOfTheClone))
	if hasClone != (err == nil) {
		s.t.Errorf("a part of the clone is there: %v", err)
	}

	return string(content), others
}

func TestAKillOrAFailureAtEachStepWithACloneKeepsAWholeCloneOrNone(t *testing.T) {
	remote := "REMOTE=" + remoteRepository(t)
	s := newSandbox(t)
	_, before := s.cloneAndOthers()

	out, err := s.start(apply, "TRACE=1", remote)
	if err != nil {
		t.Fatalf("applying: %v\n%s", err, out)
	}

	clone, after := s.cloneAndOthers()
	if clone != contentCloned {
		t.Fatalf("the clone holds %q\n%s", clone, out)
	}

	steps := stepsOf(out)
	commit := 1 + slices.IndexFunc(steps, func(step string) bool {
		return strings.HasPrefix(step, commitStart) && strings.HasSuffix(step, commitEnd)
	})

	for _, ending := range []string{"KILL_AT", "FAIL_AT"} {
		t.Run(ending, func(t *testing.T) {
			eachStep(t, len(steps), func(t *testing.T, step int) {
				s := newSandbox(t)
				if out, err := s.start(apply, remote, fmt.Sprintf("%s=%d", ending, step)); err == nil {
					t.Fatalf("the run did not stop\n%s", out)
				}

				s.recover()
				s.hasNoRunLeft()

				clone, others := s.cloneAndOthers()
				if clone != "" && clone != contentCloned {
					t.Errorf("the clone holds %q after %s", clone, steps[step-1])
				}

				if step > commit {
					if !maps.Equal(others, after) || clone == "" {
						t.Errorf("after %s the files are %q", steps[step-1], others)
					}

					return
				}

				if !maps.Equal(others, before) {
					t.Errorf("after %s the files are %q", steps[step-1], others)
				}

				if out, err := s.start(apply, remote); err != nil {
					t.Fatalf("the second run fails: %v\n%s", err, out)
				}

				if clone, others := s.cloneAndOthers(); clone != contentCloned || !maps.Equal(others, after) {
					t.Errorf("the second run gives the clone %q and the files %q", clone, others)
				}
			})
		})
	}
}

func TestASymlinkThatAppearsDuringACloneNeverLeadsOutsideTheHomeDirectory(t *testing.T) {
	remote := "REMOTE=" + remoteRepository(t)

	out, err := newSandbox(t).start(apply, "TRACE=1", remote)
	if err != nil {
		t.Fatalf("applying: %v\n%s", err, out)
	}

	eachStep(t, len(stepsOf(out)), func(t *testing.T, step int) {
		s, outside := newSandbox(t), t.TempDir()

		_, _ = s.start(apply, remote, "EDIT=symlink", fmt.Sprint("EDIT_AT=", step), "EDITED_FILE="+filepath.Join(s.home, "code"), "OUTSIDE="+outside)
		_, _ = s.start("recover")

		if entries, err := os.ReadDir(outside); err != nil || len(entries) > 0 {
			t.Errorf("the run changed the directory behind the symlink: %v with the error %v", entries, err)
		}
	})
}

func TestACanceledCloneLeavesNothing(t *testing.T) {
	s := newSandbox(t)
	before := s.snapshot()
	changes := runtypes.NewSampleChanges(runtypes.SampleSettings{HomeDir: s.home, Git: "git"})
	changes.GitCloneInHomeDir(runtypes.GitClone{Address: remoteRepository(t), Path: "code/copy"})

	run := runadapter.New(s.state)
	defer run.Release()

	checked, err := run.Check(t.Context(), changes.List())
	if err != nil {
		t.Fatal(err)
	}

	canceled, cancel := context.WithCancel(t.Context())
	cancel()

	var stopped *runadapter.RunError
	if _, err := checked.Perform(canceled); !errors.As(err, &stopped) || !stopped.IsUndone || !errors.Is(err, context.Canceled) {
		t.Errorf("a canceled clone gives %v", err)
	}

	s.holds(before)
}

func TestADirectoryThatAppearsAtThePlaceOfACloneIsNeverReplaced(t *testing.T) {
	s := newSandbox(t)
	remote := remoteRepository(t)
	changes := runtypes.NewSampleChanges(runtypes.SampleSettings{HomeDir: s.home, Git: "git"})
	changes.GitCloneInHomeDir(runtypes.GitClone{Address: remote, Path: "copy"})

	run := runadapter.New(s.state)
	defer run.Release()

	checked, err := run.Check(t.Context(), changes.List())
	if err != nil {
		t.Fatal(err)
	}

	mine := filepath.Join(s.home, "copy", "mine")
	if err := os.MkdirAll(filepath.Dir(mine), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(mine, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := checked.Perform(t.Context()); err == nil || !strings.Contains(err.Error(), "all changes were undone") {
		t.Errorf("a clone over another directory gives %v", err)
	}

	if content, err := os.ReadFile(mine); err != nil || string(content) != edited {
		t.Errorf("the file of the person holds %q with the error %v", content, err)
	}

	if _, err := os.Stat(filepath.Join(s.home, "copy", ".git")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a part of the clone is in the directory of the person: %v", err)
	}

	s.hasNoRunLeft()
}
