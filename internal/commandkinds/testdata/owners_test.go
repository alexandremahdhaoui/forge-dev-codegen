package cases_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"example.org/cases/everything/internal/adapter/runadapter"
	"example.org/cases/everything/internal/types/runtypes"
)

const (
	modeOfTheFile   = 0o644
	stateOfTheFile  = "cat state/written.json directory/theirs 2> /dev/null || echo missing"
	theirFile       = "grep -A 3 '\"name\": \"theirs\"' state/written.json; stat -c '%a %i' directory/theirs || echo missing; cat directory/theirs || true"
	refusalOfTheirs = "cannot change SANDBOX/directory/theirs, because it belongs to second list. Start the command without --only"
	leftTheirs      = "error: SANDBOX/directory/theirs stays as it is, because it belongs to second list. Start the command without --only"
)

var changesOfTheirFile = []struct {
	name, given, directory string
	fill                   func(*runtypes.SampleChanges)
}{
	{"writeManagedFile", "true", "directory", func(changes *runtypes.SampleChanges) {
		changes.WriteManagedFileInDirectory(managed("theirs", "new", "first list"))
	}},
	{"removeManagedFile", "true", "directory", func(changes *runtypes.SampleChanges) {
		changes.RemoveManagedFileInDirectory(runtypes.RemoveManagedFile{Path: "theirs"})
	}},
	{"writeFile", "true", "directory", func(changes *runtypes.SampleChanges) {
		changes.WriteFileInDirectory(written("theirs"))
	}},
	{"removeManagedFile of a missing file", "rm directory/theirs", "directory", func(changes *runtypes.SampleChanges) {
		changes.RemoveManagedFileInDirectory(runtypes.RemoveManagedFile{Path: "theirs"})
	}},
	{"writeFile through the parent directory", "true", "", func(changes *runtypes.SampleChanges) {
		changes.WriteFileInDirectory(written("directory/theirs"))
	}},
	{"writeManagedFile of a missing file through the parent directory", "rm directory/theirs", "", func(changes *runtypes.SampleChanges) {
		changes.WriteManagedFileInDirectory(managed("directory/theirs", "new", "first list"))
	}},
}

func managed(path, content, owner string) runtypes.WriteManagedFile {
	return runtypes.WriteManagedFile{Path: path, Mode: modeOfTheFile, Content: []byte(content), Owner: owner}
}

func written(path string) runtypes.WriteFile {
	return runtypes.WriteFile{
		Path: path, Mode: modeOfTheFile, Content: []byte("new"),
		Known: &runtypes.FileContent{Mode: modeOfTheFile, Content: []byte("old")},
	}
}

func (s sandbox) changesBelow(directory string, fill func(*runtypes.SampleChanges)) []runtypes.Change {
	changes := runtypes.NewSampleChanges(runtypes.SampleSettings{Directory: s.path(directory), Program: "git"})
	fill(changes)

	return changes.List()
}

func onlyTheFirstList(keep ...string) runtypes.RemoveOtherManagedFiles {
	return runtypes.RemoveOtherManagedFiles{
		Keep: keep, Owners: []string{"first list"}, UnchangedOwners: []string{"second list"},
		UnchangedOwnersHint: "Start the command without --only",
	}
}

func (s sandbox) onlyTheFirstListChanges() []runtypes.Change {
	return s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
		changes.RemoveOtherManagedFilesInDirectory(onlyTheFirstList("theirs", "ours"))
	})
}

func (s sandbox) runs(changes []runtypes.Change) (shown, failures []string, err error) {
	run := runadapter.New(s.path("state"))
	defer run.Release()

	checked, err := run.Check(context.Background(), changes)
	if err != nil {
		return nil, nil, err
	}

	for _, change := range checked.Show() {
		line := change.Action + " " + change.Target
		if change.After != nil {
			line += " becomes " + string(change.After.Content)
		}

		shown = append(shown, s.hidden(strings.TrimSpace(line)))
	}

	for _, text := range checked.Failures() {
		failures = append(failures, s.hidden(text))
	}

	_, err = checked.Perform(context.Background())

	return shown, failures, err
}

func sandboxWithAFileOfTheSecondList(t *testing.T) sandbox {
	t.Helper()

	s := newSandbox(t)
	if _, _, err := s.runs(s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
		changes.WriteManagedFileInDirectory(managed("theirs", "old", "second list"))
	})); err != nil {
		t.Fatal(err)
	}

	return s
}

func inBothOrders(one, two []runtypes.Change) map[string][]runtypes.Change {
	return map[string][]runtypes.Change{" before": slices.Concat(one, two), " after": slices.Concat(two, one)}
}

func (s sandbox) reports(changes []runtypes.Change, wantShown, wantFailures []string) {
	s.t.Helper()

	shown, failures, err := s.runs(changes)
	s.shows(shown, wantShown, err)

	if !slices.Equal(failures, wantFailures) {
		s.t.Errorf("the run ends with %q, want %q", failures, wantFailures)
	}
}

func TestNoChangeTouchesAFileOfAnUnchangedOwner(t *testing.T) {
	for _, scenario := range changesOfTheirFile {
		for _, order := range []string{" before", " after"} {
			t.Run(scenario.name+order, func(t *testing.T) {
				s := sandboxWithAFileOfTheSecondList(t)
				s.run(scenario.given)

				before := s.run(stateOfTheFile)
				changes := inBothOrders(s.changesBelow(scenario.directory, scenario.fill), s.onlyTheFirstListChanges())[order]

				_, _, err := s.runs(changes)
				s.refuses(err, refusalOfTheirs)
				s.prints(stateOfTheFile, before)
			})
		}
	}
}

func TestAForcedRunLeavesAFileOfAnUnchangedOwnerAndPerformsEveryOtherChange(t *testing.T) {
	for _, scenario := range changesOfTheirFile {
		for _, order := range []string{" before", " after"} {
			t.Run(scenario.name+order, func(t *testing.T) {
				s := sandboxWithAFileOfTheSecondList(t)
				s.run(scenario.given)

				before := s.run(theirFile)
				others := slices.Concat(s.onlyTheFirstListChanges(), s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
					changes.WriteManagedFileInDirectory(managed("ours", "hello", "first list"))
					changes.Force(true)
				}))
				changes := inBothOrders(s.changesBelow(scenario.directory, scenario.fill), others)[order]

				for _, shown := range [][]string{{leftTheirs, "create managed SANDBOX/directory/ours becomes hello"}, {leftTheirs}} {
					s.reports(changes, shown, []string{"SANDBOX/directory/theirs was not changed"})
					s.prints(theirFile, before)
					s.prints("cat directory/ours", "hello")
					s.prints("grep -c checksum state/written.json", "2")
				}
			})
		}
	}
}

func TestAForcedRunReportsNothingAboutAFileOfAnUnchangedOwnerThatNobodyElseWants(t *testing.T) {
	s := sandboxWithAFileOfTheSecondList(t)
	before := s.run(stateOfTheFile)

	s.reports(s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
		changes.RemoveOtherManagedFilesInDirectory(onlyTheFirstList())
		changes.Force(true)
	}), nil, nil)
	s.prints(stateOfTheFile, before)
}

func TestAForcedRunRefusesARepositoryThatWouldMissTheFileOfAnUnchangedOwner(t *testing.T) {
	for _, scenario := range []struct {
		name, given string
		fill        func(*runtypes.SampleChanges)
	}{
		{"gitClone", "rm directory/theirs", func(changes *runtypes.SampleChanges) {
			changes.GitCloneInDirectory(runtypes.GitClone{Address: "/nowhere", Path: "directory/theirs"})
		}},
		{
			"gitMoveBranch",
			`cd directory; git init --quiet --initial-branch main; git add .; git commit --quiet --message one
			 git switch --quiet --create next; printf new > theirs; git commit --quiet --all --message two; git switch --quiet main`,
			func(changes *runtypes.SampleChanges) {
				changes.GitMoveBranchInDirectory(runtypes.GitMoveBranch{Path: "directory", From: "HEAD", To: "next", Message: "move"})
			},
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s := sandboxWithAFileOfTheSecondList(t)
			s.run(scenario.given)

			before := s.run(stateOfTheFile)
			others := s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
				changes.RemoveOtherManagedFilesInDirectory(onlyTheFirstList())
				changes.Force(true)
			})

			_, _, err := s.runs(slices.Concat(s.changesBelow("", scenario.fill), others))
			s.refuses(err, refusalOfTheirs)
			s.prints(stateOfTheFile, before)
		})
	}
}

func TestAFileOfAnUnchangedOwnerCanGetAnotherOwnerWhileTheWantedContentIsTheSame(t *testing.T) {
	for _, content := range []string{"old", "edited"} {
		for _, isForced := range []bool{false, true} {
			s := sandboxWithAFileOfTheSecondList(t)
			s.run("printf " + content + " > directory/theirs")

			change := s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
				changes.WriteManagedFileInDirectory(managed("theirs", "old", "first list"))
				changes.Force(isForced)
			})

			s.reports(slices.Concat(change, s.onlyTheFirstListChanges()), nil, nil)
			s.prints("cat directory/theirs", content)
			s.prints("grep -c 'first list' state/written.json", "1")
		}
	}
}
