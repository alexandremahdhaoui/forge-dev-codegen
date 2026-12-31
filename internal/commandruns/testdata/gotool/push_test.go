package runs_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"example.org/runs/internal/adapter/runadapter"
	"example.org/runs/internal/types/runtypes"
)

const remoteWithTwoTakenBranches = `git init --quiet --bare --initial-branch main ../remote &&
	git clone --quiet ../remote . 2> /dev/null && git config user.name Sample && git config user.email sample@example.org &&
	git commit --quiet --allow-empty --message theirs && git push --quiet origin HEAD:main HEAD:taken &&
	git update-ref -d HEAD && git commit --quiet --allow-empty --message ours`

type pushes struct {
	sandbox

	path    string
	changes *runtypes.SampleChanges
}

func newPushes(t *testing.T) pushes {
	t.Helper()

	s, path := newSandbox(t), filepath.Join(t.TempDir(), "repository")

	out, err := exec.Command("sh", "-c", `mkdir "$1" && cd "$1" && `+remoteWithTwoTakenBranches, "sh", path).CombinedOutput()
	if err != nil {
		t.Fatalf("making the repository: %v\n%s", err, out)
	}

	return pushes{sandbox: s, path: path, changes: runtypes.NewSampleChanges(runtypes.SampleSettings{DataDir: filepath.Dir(path), Git: "git", Shell: "sh"})}
}

func (p pushes) push(branches ...string) {
	for _, branch := range branches {
		p.changes.GitPushInDataDir(runtypes.GitPush{Path: "repository", Commit: hashOfHead(p.path), Address: p.remote(), Branch: branch})
	}
}

func (p pushes) perform() string {
	p.t.Helper()

	run := runadapter.New(p.state)
	defer run.Release()

	checked, err := run.Check(p.t.Context(), p.changes.List())
	if err != nil {
		p.t.Fatal(err)
	}

	if _, err = checked.Perform(p.t.Context()); err == nil {
		p.t.Fatal("the run hides a failure")
	}

	return strings.NewReplacer(p.path, "REPOSITORY", p.remote(), "REMOTE").Replace(err.Error())
}

func (p pushes) remote() string { return filepath.Join(filepath.Dir(p.path), "remote") }

func (p pushes) hasPushed(branch string) bool {
	return exec.Command("git", "-C", p.remote(), "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil
}

func (p pushes) contains(text string, parts ...string) {
	p.t.Helper()

	for _, part := range parts {
		if !strings.Contains(text, part) {
			p.t.Errorf("the text\n%s\ndoes not contain\n%s", text, part)
		}
	}
}

func TestEveryPushGetsItsTryAndTheErrorNamesEachFailure(t *testing.T) {
	p := newPushes(t)
	p.push("main", "first", "taken", "second")

	text := p.perform()
	p.contains(text,
		"the files are written and 2 changes failed, start the command again: \n  push 1 commit of repository, branch main to REMOTE: running git push in REPOSITORY: git ended with exit status: 1: ",
		"\n  push 1 commit of repository, branch taken to REMOTE: ")

	if strings.Count(text, "[rejected]") != 2 || strings.Contains(text, "not started") {
		t.Errorf("the error is\n%s", text)
	}

	if !p.hasPushed("first") || !p.hasPushed("second") {
		t.Errorf("a push did not get its try\n%s", text)
	}
}

func TestAProgramAfterAFailedPushStopsTheRun(t *testing.T) {
	p := newPushes(t)
	started := filepath.Join(p.home, "started")
	p.push("main", "third")
	p.changes.RunProgramShell(runtypes.RunProgram{Arguments: []string{"-c", "touch " + started}})
	p.push("fourth")

	text := p.perform()
	p.contains(text,
		"the files are written and 1 change failed, start the command again: \n  push 1 commit of repository, branch main to REMOTE: ",
		"\n  not started: start sh -c \"touch "+started+"\"\n  not started: push 1 commit of repository, branch fourth")

	if _, isStarted := snapshot(t, p.home)["/started"]; isStarted || !p.hasPushed("third") || p.hasPushed("fourth") {
		t.Errorf("the run did not stop at the program\n%s", text)
	}
}

func TestAPushThatOutlivesAKilledRunBlocksTheNextStartUntilItEnds(t *testing.T) {
	for command, isPushed := range map[string]bool{"check-ref-format": false, "push": true, "update-ref": true} {
		t.Run(command, func(t *testing.T) {
			p := newPushes(t)
			program, gate, slow := gitBehindAGate(t, command)

			p.killWhileAProgramWaits(apply, gate, program, slow, "GATE="+gate, "REPOSITORY="+p.path, "PUSH=eighth")
			p.theNextStartWaitsForTheProgram(gate, p.snapshot)
			p.hasNoRunLeft()

			if p.hasPushed("eighth") != isPushed {
				t.Errorf("after git %s the branch is pushed: %t, want %t", command, !isPushed, isPushed)
			}
		})
	}
}

func TestAPushAfterAFailedProgramDoesNotStart(t *testing.T) {
	p := newPushes(t)
	p.changes.RunProgramShell(runtypes.RunProgram{Arguments: []string{"-c", "exit 3"}})
	p.push("fifth")

	text := p.perform()
	p.contains(text, "\n  not started: push 1 commit of repository, branch fifth")

	if p.hasPushed("fifth") {
		t.Errorf("a push started after the failed program\n%s", text)
	}
}
