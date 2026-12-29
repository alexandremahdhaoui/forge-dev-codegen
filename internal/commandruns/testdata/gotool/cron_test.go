package runs_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	oldCronTable = "0 5 * * * old\n"
	newCronTable = "0 6 * * * new\n"

	fakeCrontab = `#!/bin/sh
table="${0%/*}/table"
if [ "$1" != -l ]; then
	if [ -n "$GATE" ]; then
		mkdir "$GATE" 2> /dev/null
		until [ -e "$GATE/open" ] || [ ! -e "$0" ]; do sleep 0.01; done
	fi
	exec cp "$1" "$table"
fi
if [ -e "$table" ]; then exec cat "$table"; fi
echo "no crontab for sample" >&2
exit 1
`
)

type cronSandbox struct {
	sandbox

	program string
}

func newCronSandbox(t *testing.T) cronSandbox {
	t.Helper()

	s := cronSandbox{sandbox: newSandbox(t), program: filepath.Join(t.TempDir(), "crontab")}
	if err := os.WriteFile(s.program, []byte(fakeCrontab), 0o700); err != nil {
		t.Fatal(err)
	}

	s.save(oldCronTable)

	return s
}

func (s cronSandbox) table() string { return filepath.Join(filepath.Dir(s.program), "table") }

func (s cronSandbox) save(table string) {
	s.t.Helper()

	if err := os.WriteFile(s.table(), []byte(table), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s cronSandbox) everything() map[string]string {
	s.t.Helper()

	table, err := os.ReadFile(s.table())
	if err != nil {
		s.t.Fatal(err)
	}

	files := s.snapshot()
	files["cron table"] = string(table)

	return files
}

func (s cronSandbox) change(variables ...string) (string, error) {
	return s.start(apply, append(variables, "CRONTAB="+s.program)...)
}

func changedCronTable(t *testing.T) (before, after map[string]string, steps []string, commit int) {
	t.Helper()

	s := newCronSandbox(t)
	before = s.everything()

	out, err := s.change("TRACE=1")
	if err != nil {
		t.Fatalf("changing the cron table: %v\n%s", err, out)
	}

	after = s.everything()
	if after["cron table"] != newCronTable {
		t.Fatalf("the cron table is %q\n%s", after["cron table"], out)
	}

	s.hasNoRunLeft()

	steps = stepsOf(out)
	commit = 1 + slices.IndexFunc(steps, func(step string) bool {
		return strings.HasPrefix(step, commitStart) && strings.HasSuffix(step, commitEnd)
	})

	return before, after, steps, commit
}

func TestAKillOrAFailureAtEachStepNeverSeparatesTheCronTableAndTheFiles(t *testing.T) {
	before, after, steps, commit := changedCronTable(t)

	for _, ending := range []string{"KILL_AT", "FAIL_AT"} {
		t.Run(ending, func(t *testing.T) {
			eachStep(t, len(steps), func(t *testing.T, step int) {
				s := newCronSandbox(t)
				if out, err := s.change(fmt.Sprintf("%s=%d", ending, step)); err == nil {
					t.Fatalf("the run did not stop\n%s", out)
				}

				s.recover()
				s.hasNoRunLeft()

				want := before
				if step > commit {
					want = after
				}

				if found := s.everything(); !maps.Equal(found, want) {
					t.Errorf("after %s the files are\n%q, want\n%q", steps[step-1], found, want)
				}
			})
		})
	}
}

func TestACrontabThatOutlivesAKilledRunOrAKilledRecoveryBlocksTheNextStartUntilItEnds(t *testing.T) {
	before, _, _, commit := changedCronTable(t)

	for _, action := range []string{apply, "recover"} {
		t.Run(action, func(t *testing.T) {
			s, gate := newCronSandbox(t), filepath.Join(t.TempDir(), "gate")

			if action == "recover" {
				if out, err := s.change(fmt.Sprint("KILL_AT=", commit)); err == nil {
					t.Fatalf("the run did not stop\n%s", out)
				}
			}

			s.killWhileAProgramWaits(action, gate, "CRONTAB="+s.program, "GATE="+gate)
			s.theNextStartWaitsForTheProgram(gate, s.everything)
			s.hasNoRunLeft()

			if found := s.everything(); !maps.Equal(found, before) {
				t.Errorf("the recovery leaves\n%q, want\n%q", found, before)
			}
		})
	}
}

func TestACronTableThatAPersonEditsAfterAKillStays(t *testing.T) {
	_, _, steps, commit := changedCronTable(t)

	eachStep(t, commit, func(t *testing.T, step int) {
		s := newCronSandbox(t)
		if out, err := s.change(fmt.Sprint("KILL_AT=", step)); err == nil {
			t.Fatalf("the run did not stop\n%s", out)
		}

		wasChanged := s.everything()["cron table"] == newCronTable
		s.save(edited + "\n")
		out := s.recover()

		if found := s.everything()["cron table"]; found != edited+"\n" {
			t.Errorf("after %s the edit is lost, the table is %q", steps[step-1], found)
		}

		if wasChanged && !strings.Contains(out, "the cron table was edited after the stopped run and stays") {
			t.Errorf("after %s the output does not name the edited table\n%s", steps[step-1], out)
		}
	})
}
