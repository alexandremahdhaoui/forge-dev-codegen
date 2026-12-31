package runs_test

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"example.org/runs/internal/adapter/runadapter"
	"example.org/runs/internal/types/runtypes"
)

const (
	edited      = "edit of a person"
	commitStart = "step rename "
	commitEnd   = "run.done"
	apply       = "apply"
	manage      = "manage"
	record      = "written.json"
)

func TestMain(m *testing.M) {
	action := os.Getenv("ACTION")
	if action == "" {
		os.Exit(m.Run())
	}

	if err := act(context.Background(), action, os.Getenv("HOME_DIR"), os.Getenv("STATE_DIR")); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

func hashOfHead(repository string) string {
	hash, _ := exec.Command("git", "-C", repository, "rev-parse", "HEAD").Output()

	return strings.TrimSpace(string(hash))
}

func act(ctx context.Context, action, home, state string) error {
	run := runadapter.New(state)

	report, err := run.Recover(ctx)
	fmt.Println(strings.Join(report.Kept, "\n"))

	if err != nil || action == "recover" {
		return err
	}

	repository := os.Getenv("REPOSITORY")
	git := cmp.Or(os.Getenv("GIT_PROGRAM"), "git")
	settings := runtypes.SampleSettings{HomeDir: home, Crontab: os.Getenv("CRONTAB"), DataDir: filepath.Dir(repository), Git: git}
	changes := runtypes.NewSampleChanges(settings)

	if settings.Crontab != "" {
		known, err := runadapter.NewSampleReads(settings).ReadCronTableWithCrontab(ctx)
		if err != nil {
			return err
		}

		changes.WriteCronTableWithCrontab(runtypes.WriteCronTable{Table: []byte(newCronTable), Known: known})
	}

	if branch := os.Getenv("PUSH"); branch != "" {
		changes.GitPushInDataDir(runtypes.GitPush{Path: "repository", Commit: hashOfHead(repository), Address: filepath.Join(settings.DataDir, "remote"), Branch: branch})
	} else if repository != "" {
		changes.GitMoveBranchInDataDir(runtypes.GitMoveBranch{Path: "repository", From: "HEAD", To: "next", Message: "move"})
	}

	if remote := os.Getenv("REMOTE"); remote != "" {
		changes.GitCloneInHomeDir(runtypes.GitClone{Address: remote, Path: "code/copy"})
	}

	if action == manage {
		changes.WriteManagedFileInHomeDir(runtypes.WriteManagedFile{Path: "managed", Content: []byte("new managed"), Mode: 0o600, Owner: "list"})
		changes.RemoveOtherManagedFilesInHomeDir(runtypes.RemoveOtherManagedFiles{Keep: []string{"managed"}, Owners: []string{"list"}})
	} else {
		changes.WriteFileInHomeDir(runtypes.WriteFile{Path: "changed", Known: &runtypes.FileContent{Mode: 0o600, Content: []byte("old text")}, Content: []byte("new text"), Mode: 0o644})
		changes.WriteFileInHomeDir(runtypes.WriteFile{Path: "one/two/created", Content: []byte("created text"), Mode: 0o600})
		changes.WriteFileInHomeDir(runtypes.WriteFile{Path: "program", Known: &runtypes.FileContent{Mode: 0o755, Content: []byte("old program")}, Content: []byte("new program"), Mode: 0o700})
	}

	checked, err := run.Check(ctx, changes.List())
	if err != nil {
		return err
	}

	report, err = checked.Perform(ctx)
	fmt.Println(strings.Join(report.Kept, "\n"))

	return err
}

type sandbox struct {
	t           *testing.T
	home, state string
}

func newSandbox(t *testing.T) sandbox {
	t.Helper()

	root := t.TempDir()
	s := sandbox{t: t, home: filepath.Join(root, "home"), state: filepath.Join(root, "state")}

	for file, mode := range map[string]fs.FileMode{"changed": 0o600, "program": 0o755} {
		if err := os.MkdirAll(s.home, 0o755); err != nil {
			t.Fatal(err)
		}

		content := map[string]string{"changed": "old text", "program": "old program"}[file]
		if err := os.WriteFile(filepath.Join(s.home, file), []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}

	return s
}

func newManagedSandbox(t *testing.T) sandbox {
	t.Helper()

	s := newSandbox(t)
	entries := []string{}

	for _, name := range []string{"managed", "unused"} {
		content := []byte("old " + name)
		if err := os.WriteFile(filepath.Join(s.home, name), content, 0o600); err != nil {
			t.Fatal(err)
		}

		entries = append(entries, fmt.Sprintf(`{"place":{"root":%q,"name":%q},"checksum":"0600 %x","owner":"list"}`, s.home, name, sha256.Sum256(content)))
	}

	if err := os.Mkdir(s.state, 0o700); err != nil {
		t.Fatal(err)
	}

	list := `{"version":1,"files":[` + strings.Join(entries, ",") + `]}`
	if err := os.WriteFile(filepath.Join(s.state, record), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}

	return s
}

func newSandboxFor(t *testing.T, action string) sandbox {
	t.Helper()

	if action == manage {
		return newManagedSandbox(t)
	}

	return newSandbox(t)
}

func (s sandbox) snapshot() map[string]string {
	s.t.Helper()

	files := snapshot(s.t, s.home)

	list, err := os.ReadFile(filepath.Join(s.state, record))
	if err == nil {
		files[record] = strings.ReplaceAll(string(list), s.home, "HOME")
	} else if !errors.Is(err, fs.ErrNotExist) {
		s.t.Fatal(err)
	}

	return files
}

func (s sandbox) command(action string, variables ...string) *exec.Cmd {
	command := exec.Command(os.Args[0])
	command.Env = append(os.Environ(), "ACTION="+action, "HOME_DIR="+s.home, "STATE_DIR="+s.state)
	command.Env = append(command.Env, variables...)

	return command
}

func (s sandbox) start(action string, variables ...string) (string, error) {
	out, err := s.command(action, variables...).CombinedOutput()

	return string(out), err
}

func (s sandbox) killWhileAProgramWaits(action, gate string, variables ...string) {
	s.t.Helper()

	command := s.command(action, variables...)
	if err := command.Start(); err != nil {
		s.t.Fatal(err)
	}

	ended := make(chan error, 1)
	go func() { ended <- command.Wait() }()

	for {
		if _, err := os.Stat(gate); err == nil {
			break
		}

		select {
		case err := <-ended:
			s.t.Fatalf("the run ended before its program started: %v", err)
		case <-time.After(time.Millisecond):
		}
	}

	if err := command.Process.Kill(); err != nil {
		s.t.Fatal(err)
	}

	<-ended
}

func (s sandbox) theNextStartWaitsForTheProgram(gate string, everything func() map[string]string) {
	s.t.Helper()

	const isBusy = "another run is active"

	before := everything()

	if out, err := s.start("recover"); err == nil || !strings.Contains(out, isBusy) {
		s.t.Errorf("the next start gives %v while the program of the killed run still works\n%s", err, out)
	}

	if after := everything(); !maps.Equal(before, after) {
		s.t.Errorf("the next start changed\n%q to\n%q while the program of the killed run still works", before, after)
	}

	if err := os.WriteFile(filepath.Join(gate, "open"), nil, 0o600); err != nil {
		s.t.Fatal(err)
	}

	for {
		out, err := s.start("recover")
		if err == nil {
			return
		}

		if !strings.Contains(out, isBusy) {
			s.t.Fatalf("recovering: %v\n%s", err, out)
		}
	}
}

func (s sandbox) recover(variables ...string) string {
	s.t.Helper()

	out, err := s.start("recover", variables...)
	if err != nil {
		s.t.Fatalf("recovering: %v\n%s", err, out)
	}

	return out
}

func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()

	files := map[string]string{}

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		facts, err := entry.Info()
		if err != nil {
			return err
		}

		content := []byte{}
		if !entry.IsDir() {
			if content, err = os.ReadFile(path); err != nil {
				return err
			}
		}

		files[strings.TrimPrefix(path, root)] = facts.Mode().String() + " " + string(content)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return files
}

func (s sandbox) hasNoRunLeft() {
	s.t.Helper()

	entries, err := os.ReadDir(s.state)
	if err != nil {
		s.t.Fatal(err)
	}

	for _, entry := range entries {
		if entry.Name() != "lock" && entry.Name() != record {
			s.t.Errorf("the state directory still holds %s", entry.Name())
		}
	}
}

func stepsOf(out string) []string {
	steps := []string{}

	for line := range strings.Lines(out) {
		if strings.HasPrefix(line, "step ") {
			steps = append(steps, strings.TrimSpace(line))
		}
	}

	return steps
}

func statesAndSteps(t *testing.T) (before, after map[string]string, steps []string, commit int) {
	t.Helper()

	return statesAndStepsOf(t, apply)
}

func statesAndStepsOf(t *testing.T, action string) (before, after map[string]string, steps []string, commit int) {
	t.Helper()

	s := newSandboxFor(t, action)
	before = s.snapshot()

	out, err := s.start(action, "TRACE=1")
	if err != nil {
		t.Fatalf("applying: %v\n%s", err, out)
	}

	s.hasNoRunLeft()

	steps = stepsOf(out)
	commit = 1 + slices.IndexFunc(steps, func(step string) bool {
		return strings.HasPrefix(step, commitStart) && strings.HasSuffix(step, commitEnd)
	})

	if commit == 0 || maps.Equal(before, s.snapshot()) {
		t.Fatalf("the run has no commit or changes nothing: %q", steps)
	}

	return before, s.snapshot(), steps, commit
}

func (s sandbox) holds(want map[string]string) {
	s.t.Helper()

	if got := s.snapshot(); !maps.Equal(got, want) {
		s.t.Errorf("got  %q\nwant %q", got, want)
	}

	s.hasNoRunLeft()
}

func eachStep(t *testing.T, count int, work func(t *testing.T, step int)) {
	t.Helper()

	for step := 1; step <= count; step++ {
		t.Run(strconv.Itoa(step), func(t *testing.T) {
			t.Parallel()
			work(t, step)
		})
	}
}

func eachStepOfEachAction(t *testing.T, work func(t *testing.T, action string, step int, isCommitted bool, want map[string]string)) {
	t.Helper()

	for _, action := range []string{apply, manage} {
		before, after, steps, commit := statesAndStepsOf(t, action)

		t.Run(action, func(t *testing.T) {
			eachStep(t, len(steps), func(t *testing.T, step int) {
				if step > commit {
					work(t, action, step, true, after)
				} else {
					work(t, action, step, false, before)
				}
			})
		})
	}
}

func TestAKillAtEachStepEndsInTheStateBeforeOrAfterAlsoWhenTheRecoveryIsKilled(t *testing.T) {
	eachStepOfEachAction(t, func(t *testing.T, action string, step int, _ bool, want map[string]string) {
		s := newSandboxFor(t, action)
		if out, err := s.start(action, fmt.Sprint("KILL_AT=", step)); err == nil {
			t.Fatalf("the run was not killed\n%s", out)
		}

		recovery := len(stepsOf(s.recover("TRACE=1")))
		s.holds(want)

		for second := 1; second <= recovery; second++ {
			s := newSandboxFor(t, action)
			_, _ = s.start(action, fmt.Sprint("KILL_AT=", step))

			if out, err := s.start("recover", fmt.Sprint("KILL_AT=", second)); err == nil {
				t.Fatalf("the recovery was not killed at %d\n%s", second, out)
			}

			s.recover()
			s.holds(want)
		}
	})
}

func TestAFailureAtEachStepEndsInTheStateBeforeOrAfter(t *testing.T) {
	eachStepOfEachAction(t, func(t *testing.T, action string, step int, isCommitted bool, want map[string]string) {
		s := newSandboxFor(t, action)
		if out, err := s.start(action, fmt.Sprint("FAIL_AT=", step)); err == nil || !strings.Contains(out, "injected failure") {
			t.Fatalf("the run hides the failure: %v\n%s", err, out)
		}

		if isCommitted {
			s.recover()
		}

		s.holds(want)
	})
}

func (s sandbox) keepsTheEdit(out string) {
	s.t.Helper()
	s.keepsTheEditOf("changed", out)
}

func (s sandbox) keepsTheEditOf(name, out string) {
	s.t.Helper()

	for path, held := range snapshot(s.t, s.home) {
		if !strings.HasSuffix(held, edited) {
			continue
		}

		if path != "/"+name && !strings.Contains(out, filepath.Base(path)) {
			s.t.Errorf("the edit stands in %s and the output does not say so\n%s", path, out)
		}

		return
	}

	s.t.Errorf("the edit is lost\n%s", out)
}

func (s sandbox) edits(form string, step int) []string { return s.editsOf("changed", form, step) }

func (s sandbox) editsOf(name, form string, step int) []string {
	return []string{"EDIT=" + form, fmt.Sprint("EDIT_AT=", step), "EDITED_FILE=" + filepath.Join(s.home, name)}
}

func TestAnEditOfAManagedFileAtEachStepIsNeverLostAlsoWhenTheRunIsKilledAtTheNextStep(t *testing.T) {
	_, _, steps, _ := statesAndStepsOf(t, manage)

	eachStep(t, len(steps), func(t *testing.T, step int) {
		for _, name := range []string{"managed", "unused"} {
			for _, form := range []string{"by rename", "in place"} {
				for _, kill := range []int{0, step + 1} {
					s := newManagedSandbox(t)
					out, _ := s.start(manage, append(s.editsOf(name, form, step), fmt.Sprint("KILL_AT=", kill))...)
					s.keepsTheEditOf(name, out+s.recover())
					s.hasNoRunLeft()
				}
			}
		}
	})
}

func TestAnEditAtEachStepIsNeverLostAlsoWhenTheRunIsKilledAfterIt(t *testing.T) {
	_, _, steps, _ := statesAndSteps(t)

	eachStep(t, len(steps), func(t *testing.T, step int) {
		for kill := step; kill <= len(steps)+1; kill++ {
			for _, form := range []string{"by rename", "in place"} {
				s := newSandbox(t)

				variables := s.edits(form, step)
				if kill > step {
					variables = append(variables, fmt.Sprint("KILL_AT=", kill))
				}

				out, _ := s.start("apply", variables...)
				s.keepsTheEdit(out + s.recover())
				s.hasNoRunLeft()
			}
		}
	})
}

func TestAnEditDuringTheRecoveryIsNeverLost(t *testing.T) {
	_, _, steps, _ := statesAndSteps(t)

	eachStep(t, len(steps), func(t *testing.T, step int) {
		s := newSandbox(t)
		_, _ = s.start("apply", fmt.Sprint("KILL_AT=", step))

		for second := 1; second <= len(stepsOf(s.recover("TRACE=1"))); second++ {
			for _, form := range []string{"by rename", "in place"} {
				s := newSandbox(t)
				_, _ = s.start("apply", fmt.Sprint("KILL_AT=", step))

				out, _ := s.start("recover", s.edits(form, second)...)
				s.keepsTheEdit(out + s.recover())
				s.hasNoRunLeft()
			}
		}
	})
}

func lastStep(t *testing.T, steps []string, parts ...string) int {
	t.Helper()

	for i, step := range slices.Backward(steps) {
		if !slices.ContainsFunc(parts, func(part string) bool { return !strings.Contains(step, part) }) {
			return i + 1
		}
	}

	t.Fatalf("no step holds %q", parts)

	return 0
}

func TestAWriteThroughAFileThatWasOpenBeforeTheRunIsLostOnlyAfterTheLastLook(t *testing.T) {
	_, _, steps, _ := statesAndSteps(t)
	look := lastStep(t, steps, "check the old file of ", "/changed")
	removal := lastStep(t, steps, "step remove ", "/.changed.")

	eachStep(t, len(steps), func(t *testing.T, step int) {
		s := newSandbox(t)
		out, _ := s.start("apply", s.edits("through an open file", step)...)
		out += s.recover()

		if step < removal {
			s.keepsTheEdit(out)
		}

		content, err := os.ReadFile(filepath.Join(s.home, "changed"))
		if err != nil || strings.HasSuffix(string(content), edited) != (step <= look) {
			t.Errorf("the file holds %q, and the last look is step %d: %v", content, look, err)
		}
	})
}

func TestAWriteThroughAnOpenFileDuringTheRecoveryIsLostOnlyWhenTheHiddenFileIsRemoved(t *testing.T) {
	_, _, steps, _ := statesAndSteps(t)

	eachStep(t, len(steps), func(t *testing.T, step int) {
		s := newSandbox(t)
		_, _ = s.start("apply", fmt.Sprint("KILL_AT=", step))
		recovery := stepsOf(s.recover("TRACE=1"))
		removal := 1 + slices.IndexFunc(recovery, func(step string) bool {
			return strings.HasPrefix(step, "step remove ") && strings.Contains(step, "/.changed.")
		})

		for second := 1; second < removal; second++ {
			s := newSandbox(t)
			_, _ = s.start("apply", fmt.Sprint("KILL_AT=", step))

			out, _ := s.start("recover", s.edits("through an open file", second)...)
			s.keepsTheEdit(out + s.recover())
			s.hasNoRunLeft()
		}
	})
}

func TestTwoEditsOfOneFileAreBothKeptByTheRecovery(t *testing.T) {
	_, _, _, commit := statesAndSteps(t)
	s := newSandbox(t)
	_, _ = s.start("apply", fmt.Sprint("KILL_AT=", commit))

	hidden, err := filepath.Glob(filepath.Join(s.home, ".changed.*"))
	if err != nil || len(hidden) != 1 {
		t.Fatalf("the killed run left the hidden files %q: %v", hidden, err)
	}

	edits := map[string]string{hidden[0]: "first edit", filepath.Join(s.home, "changed"): "second edit"}
	for file, content := range edits {
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	out := s.recover()
	if !strings.Contains(out, filepath.Base(hidden[0])) {
		t.Errorf("the output does not name the second version\n%s", out)
	}

	for file, content := range edits {
		if held, err := os.ReadFile(file); err != nil || string(held) != content {
			t.Errorf("%s holds %q, want %q: %v", file, held, content, err)
		}
	}
}

func TestASymlinkThatAppearsDuringTheRunNeverLeadsOutsideTheDirectory(t *testing.T) {
	_, _, steps, _ := statesAndSteps(t)

	eachStep(t, len(steps), func(t *testing.T, step int) {
		s := newSandbox(t)
		outside := filepath.Join(t.TempDir(), "outside")

		if err := os.MkdirAll(filepath.Join(outside, "two"), 0o755); err != nil {
			t.Fatal(err)
		}

		before := snapshot(t, outside)
		variables := []string{"EDIT=symlink", fmt.Sprint("EDIT_AT=", step), "EDITED_FILE=" + filepath.Join(s.home, "one"), "OUTSIDE=" + outside}
		_, _ = s.start("apply", variables...)
		_, _ = s.start("recover")

		if after := snapshot(t, outside); !maps.Equal(before, after) {
			t.Errorf("the run changed the directory behind the symlink: %q", after)
		}
	})
}

func TestADamagedLogStopsTheRecoveryAndChangesNothing(t *testing.T) {
	_, _, _, commit := statesAndSteps(t)
	s := newSandbox(t)
	_, _ = s.start("apply", fmt.Sprint("KILL_AT=", commit))
	file := filepath.Join(s.state, "run.swap")

	whole, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	logs := map[string]string{
		strings.Replace(string(whole), `"version":1`, `"version":2`, 1):                                      "another version of sample-tool wrote",
		strings.Replace(string(whole), `"changed"`, `"../changed"`, 1):                                       "does not name a file below",
		strings.Replace(string(whole), `"run":`, `"runs":`, 1):                                               "is damaged. Compare each file",
		strings.Replace(string(whole), `"sample-tool-`, `"another-tool-`, 1):                                 "another version of sample-tool wrote",
		`{"version":1,"run":"sample-tool-1"}`:                                                                "is damaged. Compare each file",
		`{"version":1,"run":"sample-tool-1","directories":null,"files":null}`:                                "is damaged. Compare each file",
		`{"version":1,"run":"sample-tool-1","directories":null,"files":[{"place":{"root":"/","name":"a"}}]}`: "is damaged. Compare each file",
		strings.Replace(string(whole), `"version"`, `"VERSION"`, 1):                                          "is damaged. Compare each file",
		string(whole) + string(whole):                                                                        "is damaged. Compare each file",
		string(whole) + " and more":                                                                          "is damaged. Compare each file",
	}
	for length := range len(whole) {
		logs[string(whole[:length])] = "is damaged. Compare each file"
	}

	before := snapshot(t, s.home)

	for log, want := range logs {
		if err := os.WriteFile(file, []byte(log), 0o600); err != nil {
			t.Fatal(err)
		}

		run := runadapter.New(s.state)
		_, err := run.Recover(t.Context())
		run.Release()

		if err == nil || !strings.HasPrefix(err.Error(), "refusing the changes: ") || !strings.Contains(err.Error(), want) {
			t.Fatalf("the log %q is refused with %v, want %s", log, err, want)
		}

		if !maps.Equal(before, snapshot(t, s.home)) {
			t.Fatalf("the recovery with the log %q changed a file", log)
		}
	}
}

func TestANameThatTheLogCannotHoldIsRefusedBeforeAnyChange(t *testing.T) {
	s := newSandbox(t)
	before := snapshot(t, s.home)

	for home, name := range map[string]string{s.home: "bad\xff.txt", filepath.Join(s.home, "bad\xff"): "a.txt"} {
		changes := runtypes.NewSampleChanges(runtypes.SampleSettings{HomeDir: home})
		changes.WriteFileInHomeDir(runtypes.WriteFile{Path: name, Content: []byte("new text"), Mode: 0o600})

		run := runadapter.New(s.state)
		_, err := run.Check(t.Context(), changes.List())
		run.Release()

		if err == nil || !strings.Contains(err.Error(), "is no name in UTF-8") {
			t.Errorf("the name %q below %q is refused with %v", name, home, err)
		}
	}

	if after := snapshot(t, s.home); !maps.Equal(before, after) {
		t.Errorf("a refused name changed the directory: %q", after)
	}
}

func (s sandbox) checks(add func(*runtypes.SampleChanges)) error {
	s.t.Helper()

	changes := runtypes.NewSampleChanges(runtypes.SampleSettings{HomeDir: s.home})
	add(changes)

	run := runadapter.New(s.state)
	defer run.Release()

	_, err := run.Check(s.t.Context(), changes.List())

	return err
}

func TestAModeThatItsOwnerCannotReadIsRefusedBeforeAnyChange(t *testing.T) {
	s := newManagedSandbox(t)
	before := s.snapshot()

	for mode, shown := range map[uint32]string{0: "0000", 0o200: "0200", 0o044: "0044"} {
		want := "the mode " + shown + " does not let the owner read " + filepath.Join(s.home, "file") + ", choose a mode such as 0644"

		for name, add := range map[string]func(*runtypes.SampleChanges){
			"writeFile": func(changes *runtypes.SampleChanges) {
				changes.WriteFileInHomeDir(runtypes.WriteFile{Path: "file", Content: []byte("text"), Mode: mode})
			},
			"writeManagedFile": func(changes *runtypes.SampleChanges) {
				changes.WriteManagedFileInHomeDir(runtypes.WriteManagedFile{Path: "file", Content: []byte("text"), Mode: mode, Owner: "list"})
			},
		} {
			if err := s.checks(add); err == nil || !strings.HasSuffix(err.Error(), want) {
				t.Errorf("%s with the mode %s is refused with %v", name, shown, err)
			}
		}
	}

	if after := s.snapshot(); !maps.Equal(before, after) {
		t.Errorf("a refused mode changed the files: %q", after)
	}
}

func TestAnOwnerThatTheRecordCannotHoldIsRefusedBeforeAnyChange(t *testing.T) {
	s := newManagedSandbox(t)
	before := s.snapshot()

	err := s.checks(func(changes *runtypes.SampleChanges) {
		changes.WriteManagedFileInHomeDir(runtypes.WriteManagedFile{Path: "file", Content: []byte("text"), Mode: 0o600, Owner: "bad\xff"})
	})
	if err == nil || !strings.HasSuffix(err.Error(), `the owner "bad\xFF" is not written in UTF-8`) {
		t.Errorf("the owner is refused with %v", err)
	}

	if after := s.snapshot(); !maps.Equal(before, after) {
		t.Errorf("a refused owner changed the files: %q", after)
	}
}

func TestAFailedProgramStopsTheRunAndNamesEachProgramThatDidNotStart(t *testing.T) {
	const failed = `start sh -c "exit 3"`

	for name, test := range map[string]struct {
		later []string
		want  string
	}{
		"the last program": {nil, "the files are written and " + failed + " failed, start the command again: sh ended with exit status: 3"},
		"the second of four programs": {
			[]string{"touch started", "exit 4"},
			"the files are written and 1 change failed, start the command again: \n  " + failed + ": sh ended with exit status: 3" +
				"\n  not started: start sh -c \"touch started\"\n  not started: start sh -c \"exit 4\"",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())

			s := newSandbox(t)
			changes := runtypes.NewSampleChanges(runtypes.SampleSettings{HomeDir: s.home, Shell: "sh"})
			changes.WriteFileInHomeDir(runtypes.WriteFile{Path: "created", Content: []byte("text"), Mode: 0o600})

			for _, command := range append([]string{"exit 0", "exit 3"}, test.later...) {
				changes.RunProgramShell(runtypes.RunProgram{Arguments: []string{"-c", command}})
			}

			run := runadapter.New(s.state)
			defer run.Release()

			checked, err := run.Check(context.Background(), changes.List())
			if err != nil {
				t.Fatal(err)
			}

			if _, err := checked.Perform(context.Background()); err == nil || err.Error() != test.want {
				t.Errorf("got  %v\nwant %s", err, test.want)
			}

			if _, missing := os.Stat(filepath.Join(s.home, "created")); missing != nil {
				t.Errorf("the file is not written: %v", missing)
			}

			if _, missing := os.Stat("started"); missing == nil {
				t.Error("a program started after the failed one")
			}
		})
	}
}

func TestAHiddenCopyThatNobodyCanReadNeverStopsTheRecovery(t *testing.T) {
	before, _, steps, _ := statesAndSteps(t)
	swap := lastStep(t, steps, "step rename", "/run.stage to")

	eachStep(t, swap, func(t *testing.T, step int) {
		s := newSandbox(t)
		_, _ = s.start("apply", fmt.Sprint("KILL_AT=", step))

		hidden, err := filepath.Glob(filepath.Join(s.home, ".*sample-tool-*"))
		if err != nil {
			t.Fatal(err)
		}

		for _, file := range hidden {
			if err := os.Chmod(file, 0); err != nil {
				t.Fatal(err)
			}
		}

		s.recover()
		s.holds(before)
	})
}

func TestTwoChangesOfOneFileAreRefusedAlsoWhenOneOfThemChangesNothing(t *testing.T) {
	s := newManagedSandbox(t)
	before := s.snapshot()

	same := func(changes *runtypes.SampleChanges) {
		changes.WriteManagedFileInHomeDir(runtypes.WriteManagedFile{Path: "managed", Content: []byte("old managed"), Mode: 0o600, Owner: "list"})
	}
	other := func(changes *runtypes.SampleChanges) {
		changes.WriteFileInHomeDir(runtypes.WriteFile{Path: "managed", Known: &runtypes.FileContent{Mode: 0o600, Content: []byte("old managed")}, Content: []byte("new managed"), Mode: 0o600})
	}

	for _, both := range [][]func(*runtypes.SampleChanges){{same, other}, {other, same}} {
		changes := runtypes.NewSampleChanges(runtypes.SampleSettings{HomeDir: s.home})
		for _, add := range both {
			add(changes)
		}

		run := runadapter.New(s.state)
		_, err := run.Check(t.Context(), changes.List())
		run.Release()

		if err == nil || !strings.HasSuffix(err.Error(), "two changes name "+filepath.Join(s.home, "managed")) {
			t.Errorf("the two changes are refused with %v", err)
		}
	}

	if after := s.snapshot(); !maps.Equal(before, after) {
		t.Errorf("a refused list changed the files: %q", after)
	}
}

func TestOnlyTheOwnerReadsTheLogOfARun(t *testing.T) {
	_, _, _, commit := statesAndSteps(t)
	s := newSandbox(t)
	_, _ = s.start("apply", fmt.Sprint("KILL_AT=", commit))

	for path, want := range map[string]fs.FileMode{s.state: 0o700, filepath.Join(s.state, "run.swap"): 0o600} {
		facts, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}

		if got := facts.Mode().Perm(); got != want {
			t.Errorf("%s has the mode %o, want %o", path, got, want)
		}
	}
}

func TestASecondRunIsRefusedWhileTheFirstOneWorks(t *testing.T) {
	s := newSandbox(t)

	first := runadapter.New(s.state)
	if _, err := first.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}

	if out, err := s.start("apply"); err == nil || !strings.Contains(out, "another run is active") {
		t.Fatalf("the second run got %v\n%s", err, out)
	}

	first.Release()

	if out, err := s.start("apply"); err != nil {
		t.Fatalf("the run after the first one got %v\n%s", err, out)
	}
}

func TestEverySyncHappensBeforeTheStepThatDependsOnIt(t *testing.T) {
	_, _, steps, commit := statesAndSteps(t)
	swap := lastStep(t, steps, "step rename", "/run.stage to")
	stage := lastStep(t, steps[:swap-1], "step rename", "/run.stage")

	for name, renaming := range map[string]int{"stage": stage, "swap": swap, "done": commit} {
		if next := steps[renaming]; !strings.HasPrefix(next, "step sync directory") || !strings.HasSuffix(next, "/state") {
			t.Errorf("after the phase %s the next step is %q", name, next)
		}
	}

	for i, step := range steps[:swap] {
		created, isFile := strings.CutPrefix(step, "step create /")
		if isFile && !slices.Contains(steps[i:swap], "step sync file /"+created) {
			t.Errorf("no sync follows %q before the swap", step)
		}
	}

	flips := lastStep(t, steps[:commit-1], "/home/", " to ")
	for _, directory := range []string{"/home", "/home/one", "/home/one/two"} {
		if lastStep(t, steps[:swap-1], "sync directory", directory) < stage || lastStep(t, steps[:commit-1], "sync directory", directory) < flips {
			t.Errorf("%s is not synced before the next phase", directory)
		}
	}
}
