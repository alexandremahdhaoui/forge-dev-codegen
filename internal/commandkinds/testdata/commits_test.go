package cases_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"example.org/cases/gitbuildcommit/internal/adapter/runadapter"
	"example.org/cases/gitbuildcommit/internal/types/runtypes"
)

func repositoryWithAChange(t *testing.T) (sandbox, runtypes.SampleSettings) {
	t.Helper()

	s := newSandbox(t)
	s.run("git init --quiet --initial-branch main repository")
	s.run("printf one > repository/file")
	s.run("git -C repository add .")
	s.run("git -C repository commit --quiet --message one")
	s.run("printf two > repository/file")

	return s, runtypes.SampleSettings{Directory: s.root, Program: "git"}
}

func TestCommitsThatAreBuiltAtTheSameTimeNeverMeetInOneIndex(t *testing.T) {
	s, settings := repositoryWithAChange(t)
	request := runtypes.GitBuildCommit{Path: "repository", Parent: "HEAD", Content: runtypes.CommitContent{WorkingDirectory: true}, Message: "two"}

	var calls sync.WaitGroup
	for range 16 {
		calls.Go(func() {
			built, err := runadapter.NewSampleReads(settings).GitBuildCommitInDirectory(context.Background(), request)
			if err != nil || string(built.Files["file"].Content) != "two" {
				t.Errorf("a commit is %+v with the error %v", built, err)
			}
		})
	}

	calls.Wait()
	s.prints("ls repository/.git | grep index", "index")
}

func TestACanceledCommitLeavesNoIndex(t *testing.T) {
	s, settings := repositoryWithAChange(t)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	request := runtypes.GitBuildCommit{Path: "repository", Parent: "HEAD", Content: runtypes.CommitContent{WorkingDirectory: true}, Message: "two"}
	if built, err := runadapter.NewSampleReads(settings).GitBuildCommitInDirectory(canceled, request); err == nil {
		t.Errorf("a canceled commit is %+v", built)
	}

	s.prints("ls repository/.git | grep index", "index")
}

func TestTheContentOfACommitIsTheWorkingDirectoryOrAnOldCommitAndNeverBothOrNone(t *testing.T) {
	_, settings := repositoryWithAChange(t)

	for _, content := range []runtypes.CommitContent{{}, {WorkingDirectory: true, OldCommit: &runtypes.OldCommit{Commit: "HEAD"}}} {
		request := runtypes.GitBuildCommit{Path: "repository", Parent: "HEAD", Content: content, Message: "two"}

		_, err := runadapter.NewSampleReads(settings).GitBuildCommitInDirectory(context.Background(), request)
		if err == nil || !strings.Contains(err.Error(), "the content of a commit is the working directory or an old commit") {
			t.Errorf("the content %+v gives %v", content, err)
		}
	}
}
