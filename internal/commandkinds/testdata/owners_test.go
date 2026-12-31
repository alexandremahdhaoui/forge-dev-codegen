package cases_test

import (
	"context"
	"slices"
	"testing"

	"example.org/cases/everything/internal/adapter/runadapter"
	"example.org/cases/everything/internal/types/runtypes"
)

const (
	modeOfTheFile  = 0o644
	stateOfTheFile = "cat state/written.json directory/theirs 2> /dev/null || echo missing"
)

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
	changes := runtypes.NewSampleChanges(runtypes.SampleSettings{Directory: s.path(directory), Program: "sh"})
	fill(changes)

	return changes.List()
}

func (s sandbox) onlyTheFirstListChanges() []runtypes.Change {
	return s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
		changes.RemoveOtherManagedFilesInDirectory(runtypes.RemoveOtherManagedFiles{
			Keep: []string{"theirs"}, Owners: []string{"first list"}, UnchangedOwners: []string{"second list"},
			UnchangedOwnersHint: "Start the command without --only",
		})
	})
}

func (s sandbox) runs(changes []runtypes.Change) error {
	run := runadapter.New(s.path("state"))
	defer run.Release()

	checked, err := run.Check(context.Background(), changes)
	if err != nil {
		return err
	}

	_, err = checked.Perform(context.Background())

	return err
}

func sandboxWithAFileOfTheSecondList(t *testing.T) sandbox {
	t.Helper()

	s := newSandbox(t)
	if err := s.runs(s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
		changes.WriteManagedFileInDirectory(managed("theirs", "old", "second list"))
	})); err != nil {
		t.Fatal(err)
	}

	return s
}

func TestNoChangeTouchesAFileOfAnUnchangedOwner(t *testing.T) {
	for _, scenario := range []struct {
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
	} {
		for order, isFirst := range map[string]bool{" before": true, " after": false} {
			t.Run(scenario.name+order, func(t *testing.T) {
				s := sandboxWithAFileOfTheSecondList(t)
				s.run(scenario.given)

				before := s.run(stateOfTheFile)
				change, others := s.changesBelow(scenario.directory, scenario.fill), s.onlyTheFirstListChanges()

				changes := slices.Concat(others, change)
				if isFirst {
					changes = slices.Concat(change, others)
				}

				s.refuses(s.runs(changes), "cannot change SANDBOX/directory/theirs, because it belongs to second list. Start the command without --only")
				s.prints(stateOfTheFile, before)
			})
		}
	}
}

func TestAFileOfAnUnchangedOwnerCanGetAnotherOwnerWhileTheWantedContentIsTheSame(t *testing.T) {
	for _, content := range []string{"old", "edited"} {
		s := sandboxWithAFileOfTheSecondList(t)
		s.run("printf " + content + " > directory/theirs")

		change := s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
			changes.WriteManagedFileInDirectory(managed("theirs", "old", "first list"))
		})
		if err := s.runs(slices.Concat(change, s.onlyTheFirstListChanges())); err != nil {
			t.Fatal(err)
		}

		s.prints("cat directory/theirs", content)
		s.prints("grep -c 'first list' state/written.json", "1")
	}
}
