package cases_test

import (
	"context"
	"testing"

	"example.org/cases/everything/internal/adapter/runadapter"
	"example.org/cases/everything/internal/types/runtypes"
)

const modeOfTheFile = 0o644

func managed(content, owner string) runtypes.WriteManagedFile {
	return runtypes.WriteManagedFile{Path: "theirs", Mode: modeOfTheFile, Content: []byte(content), Owner: owner}
}

func onlyTheFirstListChanges() runtypes.RemoveOtherManagedFiles {
	return runtypes.RemoveOtherManagedFiles{Keep: []string{"theirs"}, Owners: []string{"first list"}, UnchangedOwners: []string{"second list"}}
}

func (s sandbox) runs(fill func(*runtypes.SampleChanges)) error {
	s.t.Helper()

	changes := runtypes.NewSampleChanges(runtypes.SampleSettings{Directory: s.path("directory"), Program: "sh", Repository: s.path("repository")})
	fill(changes)

	run := runadapter.New(s.path("state"))
	defer run.Release()

	checked, err := run.Check(context.Background(), changes.List())
	if err != nil {
		return err
	}

	_, err = checked.Perform(context.Background())

	return err
}

func sandboxWithAFileOfTheSecondList(t *testing.T) sandbox {
	t.Helper()

	s := newSandbox(t)
	if err := s.runs(func(changes *runtypes.SampleChanges) {
		changes.WriteManagedFileInDirectory(managed("old", "second list"))
	}); err != nil {
		t.Fatal(err)
	}

	return s
}

func TestNoChangeTouchesAFileOfAnUnchangedOwner(t *testing.T) {
	for kind, change := range map[string]func(*runtypes.SampleChanges){
		"writeManagedFile": func(changes *runtypes.SampleChanges) {
			changes.WriteManagedFileInDirectory(managed("new", "first list"))
		},
		"removeManagedFile": func(changes *runtypes.SampleChanges) {
			changes.RemoveManagedFileInDirectory(runtypes.RemoveManagedFile{Path: "theirs"})
		},
		"writeFile": func(changes *runtypes.SampleChanges) {
			changes.WriteFileInDirectory(runtypes.WriteFile{
				Path: "theirs", Mode: modeOfTheFile, Content: []byte("new"),
				Known: &runtypes.FileContent{Mode: modeOfTheFile, Content: []byte("old")},
			})
		},
	} {
		for order, isFirst := range map[string]bool{" before": true, " after": false} {
			t.Run(kind+order, func(t *testing.T) {
				s := sandboxWithAFileOfTheSecondList(t)
				record := s.run("cat state/written.json")

				s.refuses(s.runs(func(changes *runtypes.SampleChanges) {
					if isFirst {
						change(changes)
					}

					changes.RemoveOtherManagedFilesInDirectory(onlyTheFirstListChanges())

					if !isFirst {
						change(changes)
					}
				}), "cannot change SANDBOX/directory/theirs, because it belongs to second list. Start the command again and include second list")
				s.prints("cat directory/theirs", "old")
				s.prints("cat state/written.json", record)
			})
		}
	}
}

func TestAnEqualFileOfAnUnchangedOwnerCanGetAnotherOwner(t *testing.T) {
	s := sandboxWithAFileOfTheSecondList(t)

	if err := s.runs(func(changes *runtypes.SampleChanges) {
		changes.WriteManagedFileInDirectory(managed("old", "first list"))
		changes.RemoveOtherManagedFilesInDirectory(onlyTheFirstListChanges())
	}); err != nil {
		t.Fatal(err)
	}

	s.prints("cat directory/theirs", "old")
	s.prints("grep -c 'first list' state/written.json", "1")
}
