package cases_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"example.org/cases/everything/internal/adapter/runadapter"
	"example.org/cases/everything/internal/types/runtypes"
)

const (
	modeOfTheFile    = 0o644
	stateOfTheFile   = "cat state/written.json directory/theirs 2> /dev/null || echo missing"
	theirFile        = "grep -A 3 '\"name\": \"theirs\"' state/written.json; stat -c '%a %i' directory/theirs || echo missing; cat directory/theirs || true"
	hintOfTheirs     = "Start the command without --only"
	theirsNotChanged = "SANDBOX/directory/theirs was not changed"
	refusalOfTheirs  = "cannot change SANDBOX/directory/theirs, because it belongs to second list. Start the command without --only"
	leftTheirs       = "error: SANDBOX/directory/theirs stays as it is, because it belongs to second list. Start the command without --only"
	withoutOwner     = "cannot find second list, but its files are still installed. Add second list again, or delete the files: SANDBOX/directory/theirs"
	leftWithoutOwner = "error: SANDBOX/directory/theirs stays as it is, because it belongs to second list. The command cannot find second list. Add second list again, or delete the file"

	refusalWithoutOwner      = "cannot change SANDBOX/directory/theirs, because it belongs to second list. The command cannot find second list. Add second list again, or remove the file from this repository with a commit"
	removeTheFileWithACommit = `cd directory; git rm --quiet theirs; git commit --quiet --message three
		git switch --quiet --force-create next; printf hello > ours; git add ours; git commit --quiet --message four; git switch --quiet main`
	behindASymlink = "SANDBOX/directory/deep is a symlink, and a directory is needed there, move the symlink away and start the command again"
	replaced       = "SANDBOX/directory leads to another directory now, so each installed file below it counts as edited by the user"

	contentOfTheState = "test -e state && echo $(find state | LC_ALL=C sort) || echo missing"

	aRepositoryNeedsTheFile = ". --force changes nothing here, because a repository without one of its files looks like an edit of the user"
)

var changesOfTheirFile = []struct {
	name, given, directory string
	fill                   func(*runtypes.SampleChanges)
}{
	{"writeManagedFile", "true", "directory", func(changes *runtypes.SampleChanges) {
		changes.WriteManagedFileInDirectory(managed("theirs", "new", "first list"))
	}},
	{"removeManagedFile", "true", "directory", func(changes *runtypes.SampleChanges) {
		changes.RemoveManagedFileInDirectory(runtypes.RemoveManagedFile{Path: "theirs", Owner: "first list"})
	}},
	{"writeFile", "true", "directory", func(changes *runtypes.SampleChanges) {
		changes.WriteFileInDirectory(written("theirs"))
	}},
	{"removeManagedFile of a missing file", "rm directory/theirs", "directory", func(changes *runtypes.SampleChanges) {
		changes.RemoveManagedFileInDirectory(runtypes.RemoveManagedFile{Path: "theirs", Owner: "first list"})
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
	return runtypes.RemoveOtherManagedFiles{Keep: keep, Owners: []string{"first list"}}
}

func leaveTheSecondList(changes *runtypes.SampleChanges, keep ...string) {
	changes.RemoveOtherManagedFilesInDirectory(onlyTheFirstList(keep...))
	changes.LeaveFilesOf("second list", hintOfTheirs)
}

func (s sandbox) onlyTheFirstListChanges() []runtypes.Change {
	return s.changesBelow("directory", func(changes *runtypes.SampleChanges) { leaveTheSecondList(changes, "theirs", "ours") })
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
					s.reports(changes, shown, []string{theirsNotChanged})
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
		leaveTheSecondList(changes)
		changes.Force(true)
	}), nil, nil)
	s.prints(stateOfTheFile, before)
}

func TestNoChangeTouchesAnInstalledFileOfAnOwnerThatNobodyNamed(t *testing.T) {
	for _, scenario := range changesOfTheirFile {
		t.Run(scenario.name, func(t *testing.T) {
			s := sandboxWithAFileOfTheSecondList(t)
			s.run(scenario.given)

			before := s.run(theirFile)
			changes := func(isForced bool) []runtypes.Change {
				return slices.Concat(s.changesBelow(scenario.directory, scenario.fill), s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
					changes.WriteManagedFileInDirectory(managed("ours", "hello", "first list"))
					changes.Force(isForced)
				}))
			}

			_, _, err := s.runs(changes(false))
			if scenario.given != "true" {
				if err != nil {
					t.Fatal(err)
				}

				return
			}

			s.refuses(err, withoutOwner)
			s.prints(theirFile, before)
			s.prints("ls directory", "theirs")

			s.reports(changes(true), []string{leftWithoutOwner, "create managed SANDBOX/directory/ours becomes hello"}, []string{theirsNotChanged})
			s.prints(theirFile, before)
		})
	}
}

func TestAForcedRunLeavesTheFileWhenSomethingElseStandsAtItsPlace(t *testing.T) {
	const state = "ls -l directory; cat state/written.json"

	for _, given := range []string{"mkdir directory/theirs", "ln -s ours directory/theirs"} {
		for _, isNamed := range []bool{true, false} {
			s := sandboxWithAFileOfTheSecondList(t)
			s.run("rm directory/theirs; " + given)

			before, left := s.run(state), leftWithoutOwner
			changes := s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
				changes.WriteManagedFileInDirectory(managed("theirs", "new", "first list"))

				if isNamed {
					changes.LeaveFilesOf("second list", hintOfTheirs)

					left = leftTheirs
				}

				changes.Force(true)
			})

			s.reports(changes, []string{left}, []string{theirsNotChanged})
			s.prints(state, before)
		}
	}
}

func TestANewOwnerWithAnotherSpellingOfThePathReplacesThePresentEntry(t *testing.T) {
	for _, first := range []struct{ directory, path string }{{"", "directory/theirs"}, {"link", "theirs"}} {
		t.Run("below "+first.directory, func(t *testing.T) {
			s := newSandbox(t)
			s.run("mkdir directory; ln -s directory link")

			installed := s.changesBelow(first.directory, func(changes *runtypes.SampleChanges) {
				changes.WriteManagedFileInDirectory(managed(first.path, "old", "first list"))
			})
			taken := s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
				changes.WriteManagedFileInDirectory(managed("theirs", "old", "second list"))
				changes.RemoveOtherManagedFilesInDirectory(runtypes.RemoveOtherManagedFiles{Keep: []string{"theirs"}, Owners: []string{"first list", "second list"}})
			})

			for _, changes := range [][]runtypes.Change{installed, taken} {
				if _, _, err := s.runs(changes); err != nil {
					t.Fatal(err)
				}
			}

			s.prints(`grep -o '"owner".*' state/written.json`, `"owner": "second list"`)

			for _, directory := range []string{first.directory, "directory"} {
				s.reports(s.changesBelow(directory, func(changes *runtypes.SampleChanges) { leaveTheSecondList(changes) }), nil, nil)
				s.prints("cat directory/theirs", "old")
			}
		})
	}
}

func TestASymlinkToTheDirectoryLeadsToTheSameFile(t *testing.T) {
	throughTheLink := func(text string) string { return strings.ReplaceAll(text, "directory", "link") }

	s := sandboxWithAFileOfTheSecondList(t)
	s.run("ln -s directory link")

	before := s.run(stateOfTheFile)
	changes := s.changesBelow("link", func(changes *runtypes.SampleChanges) {
		changes.WriteManagedFileInDirectory(managed("theirs", "old", "first list"))
		changes.LeaveFilesOf("second list", hintOfTheirs)
	})

	_, _, err := s.runs(changes)
	s.refuses(err, throughTheLink(refusalOfTheirs))

	s.reports(append(changes, runtypes.Force{IsForced: true}), []string{throughTheLink(leftTheirs)}, []string{throughTheLink(theirsNotChanged)})
	s.prints(stateOfTheFile, before)

	write := func(changes *runtypes.SampleChanges) {
		changes.WriteManagedFileInDirectory(managed("theirs", "new", "second list"))
	}

	_, _, err = s.runs(slices.Concat(s.changesBelow("link", write), s.changesBelow("directory", write)))
	s.refuses(err, "two changes name SANDBOX/directory/theirs")
	s.prints(stateOfTheFile, before)
}

func TestAnOwnerWithoutANameIsRefused(t *testing.T) {
	for name, fill := range map[string]func(*runtypes.SampleChanges){
		"writeManagedFile": func(changes *runtypes.SampleChanges) {
			changes.WriteManagedFileInDirectory(managed("theirs", "old", ""))
		},
		"removeManagedFile": func(changes *runtypes.SampleChanges) {
			changes.RemoveManagedFileInDirectory(runtypes.RemoveManagedFile{Path: "theirs"})
		},
		"removeOtherManagedFiles": func(changes *runtypes.SampleChanges) {
			changes.RemoveOtherManagedFilesInDirectory(runtypes.RemoveOtherManagedFiles{Owners: []string{""}})
		},
		"LeaveFilesOf": func(changes *runtypes.SampleChanges) { changes.LeaveFilesOf("", hintOfTheirs) },
	} {
		t.Run(name, func(t *testing.T) {
			s := sandboxWithAFileOfTheSecondList(t)
			before := s.run(stateOfTheFile)

			_, _, err := s.runs(s.changesBelow("directory", fill))
			s.refuses(err, "the name of an owner is empty")
			s.prints(stateOfTheFile, before)
		})
	}
}

func TestARepositoryThatWouldMissTheFileOfAnotherOwnerIsRefusedAlsoWithForce(t *testing.T) {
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
		for _, run := range []struct{ isNamed, isForced bool }{{true, false}, {true, true}, {false, false}, {false, true}} {
			if scenario.name == "gitClone" && !run.isNamed {
				continue
			}

			t.Run(fmt.Sprintf("%s %+v", scenario.name, run), func(t *testing.T) {
				s := sandboxWithAFileOfTheSecondList(t)
				s.run(scenario.given)

				before, want := s.run(stateOfTheFile), refusalWithoutOwner
				others := s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
					if run.isNamed {
						leaveTheSecondList(changes)

						want = refusalOfTheirs
					}

					changes.Force(run.isForced)
				})

				changes := slices.Concat(s.changesBelow("", scenario.fill), others)

				_, _, err := s.runs(changes)
				s.refuses(err, want)

				if strings.HasSuffix(err.Error(), aRepositoryNeedsTheFile) != run.isForced {
					t.Errorf("the refusal is %s", err)
				}

				s.prints(stateOfTheFile, before)

				if !run.isNamed {
					s.run(removeTheFileWithACommit)

					if _, _, err := s.runs(changes); err != nil {
						t.Fatal(err)
					}

					s.prints("ls directory", "ours")
				}
			})
		}
	}
}

func TestAFileRemovedWithACommitIsAConflictWhileTheOtherBranchChangesItAndGitSolvesIt(t *testing.T) {
	s := sandboxWithAFileOfTheSecondList(t)
	s.run(`cd directory; git init --quiet --initial-branch main; git add .; git commit --quiet --message one
		git switch --quiet --create next; printf new > theirs; git commit --quiet --all --message two; git switch --quiet main
		git rm --quiet theirs; git commit --quiet --message three`)

	reads := runadapter.NewSampleReads(runtypes.SampleSettings{Directory: s.path(""), Program: "git"})
	request := runtypes.GitBuildMerge{Path: "directory", Ours: "main", Theirs: "next", Message: "both"}

	_, err := reads.GitBuildMergeInDirectory(context.Background(), request)
	s.refuses(err, "the merge has a conflict in theirs")

	s.run("cd directory; git merge --quiet next || git rm --quiet theirs; git commit --quiet --message solved")

	if _, err := reads.GitBuildMergeInDirectory(context.Background(), request); err != nil {
		t.Fatal(err)
	}

	s.prints("ls directory", "")
}

func TestAFileBehindASymlinkStaysAndAForcedRunPerformsEveryOtherChange(t *testing.T) {
	for name, fill := range map[string]func(*runtypes.SampleChanges){
		"nobody names the owner": func(changes *runtypes.SampleChanges) {
			changes.RemoveOtherManagedFilesInDirectory(onlyTheFirstList("ours"))
		},
		"another owner wants the file": func(changes *runtypes.SampleChanges) {
			changes.WriteManagedFileInDirectory(managed("deep/theirs", "new", "first list"))
		},
		"the owner writes the file": func(changes *runtypes.SampleChanges) {
			changes.WriteManagedFileInDirectory(managed("deep/theirs", "new", "second list"))
		},
		"the owner drops the file": func(changes *runtypes.SampleChanges) {
			changes.RemoveManagedFileInDirectory(runtypes.RemoveManagedFile{Path: "deep/theirs", Owner: "second list"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSandbox(t)
			if _, _, err := s.runs(s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
				changes.WriteManagedFileInDirectory(managed("deep/theirs", "old", "second list"))
			})); err != nil {
				t.Fatal(err)
			}

			s.run("mv directory/deep elsewhere; ln -s ../elsewhere directory/deep")

			changes := func(isForced bool) []runtypes.Change {
				return s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
					changes.WriteManagedFileInDirectory(managed("ours", "hello", "first list"))
					fill(changes)
					changes.Force(isForced)
				})
			}

			_, _, err := s.runs(changes(false))
			s.refuses(err, behindASymlink)
			s.prints("ls directory", "deep")

			s.reports(changes(true), []string{
				"error: SANDBOX/directory/deep/theirs stays as it is, because it belongs to second list, and " + behindASymlink,
				"create managed SANDBOX/directory/ours becomes hello",
			}, []string{"SANDBOX/directory/deep/theirs was not changed"})
			s.prints("cat elsewhere/theirs directory/ours", "oldhello")
			s.prints("grep -c 'second list' state/written.json", "1")
		})
	}
}

func TestAReplacedDirectoryStopsNoOtherChangeAndItsFilesCountAsEdited(t *testing.T) {
	s := sandboxWithAFileOfTheSecondList(t)
	write := func(directory string, request runtypes.WriteManagedFile, isForced bool) []runtypes.Change {
		return s.changesBelow(directory, func(changes *runtypes.SampleChanges) {
			changes.WriteManagedFileInDirectory(request)
			changes.Force(isForced)
		})
	}

	if _, _, err := s.runs(write("second", managed("kept", "hello", "first list"), false)); err != nil {
		t.Fatal(err)
	}

	s.run("mv directory moved; ln -s moved directory; rm -r second; printf file > second; mkdir third")

	ours := write("third", managed("ours", "hello", "first list"), false)
	s.reports(ours, []string{replaced, "create managed SANDBOX/third/ours becomes hello"}, nil)
	s.reports(ours, nil, nil)
	s.prints(`grep -c '"owner"' state/written.json`, "3")

	theirs := managed("theirs", "new", "second list")
	_, _, err := s.runs(write("directory", theirs, false))
	s.refuses(err, "SANDBOX/directory/theirs was edited after sample-tool wrote it")
	s.reports(write("directory", theirs, true), []string{"change edited managed SANDBOX/directory/theirs becomes new"}, nil)
	s.prints("cat moved/theirs", "new")

	kept := managed("kept", "new", "first list")
	if _, _, err := s.runs(write("second", kept, false)); err == nil {
		t.Error("the run writes a file below a file")
	}

	shown, failures, err := s.runs(write("second", kept, true))
	if err != nil || len(shown) != 1 || !strings.HasPrefix(shown[0], "error: SANDBOX/second/kept stays as it is, because it belongs to first list, and ") {
		t.Errorf("the forced run shows %q and ends with %v", shown, err)
	}

	if !slices.Equal(failures, []string{"SANDBOX/second/kept was not changed"}) {
		t.Errorf("the forced run ends with %q", failures)
	}

	s.prints("cat second", "file")
}

func TestADirectoryThatBecameALinkToAnotherInstalledDirectoryLeavesTheFilesThereToTheirOwner(t *testing.T) {
	s := sandboxWithAFileOfTheSecondList(t)
	changes := s.changesBelow("other", func(changes *runtypes.SampleChanges) {
		changes.WriteManagedFileInDirectory(managed("theirs", "hello", "first list"))
	})

	if _, _, err := s.runs(changes); err != nil {
		t.Fatal(err)
	}

	s.run("rm -r directory; ln -s other directory")
	s.reports(changes, []string{replaced}, nil)
	s.reports(changes, nil, nil)
	s.prints(`grep -o '"owner".*' state/written.json`, `"owner": "first list"`)
}

func (s sandbox) forcedRunOf(writer string, unchangedOwners ...string) []runtypes.Change {
	return s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
		request := runtypes.RemoveOtherManagedFiles{
			Owners: slices.DeleteFunc([]string{"first list", "second list"}, func(owner string) bool { return slices.Contains(unchangedOwners, owner) }),
		}

		if writer != "" {
			changes.WriteManagedFileInDirectory(managed("theirs", "old", writer))

			request.Keep = []string{"theirs"}
		}

		changes.RemoveOtherManagedFilesInDirectory(request)

		for _, owner := range unchangedOwners {
			changes.LeaveFilesOf(owner, hintOfTheirs)
		}

		changes.Force(true)
	})
}

func TestAFileGetsAnotherOwnerOnlyAfterARunThatReadItsOwnerWithoutTheFile(t *testing.T) {
	start := func(t *testing.T) (sandbox, string) {
		t.Helper()

		s := sandboxWithAFileOfTheSecondList(t)
		before := s.run(stateOfTheFile)
		s.reports(s.forcedRunOf("first list", "second list"), []string{leftTheirs}, []string{theirsNotChanged})
		s.prints(stateOfTheFile, before)

		return s, before
	}

	t.Run("the owner is still broken", func(t *testing.T) {
		s, before := start(t)
		s.reports(s.forcedRunOf("", "second list"), nil, nil)
		s.prints(stateOfTheFile, before)
	})

	t.Run("the owner was repaired and lists the file", func(t *testing.T) {
		s, before := start(t)
		for _, changes := range [][]runtypes.Change{s.forcedRunOf("second list"), s.forcedRunOf("second list", "first list"), s.forcedRunOf("", "second list")} {
			s.reports(changes, nil, nil)
			s.prints(stateOfTheFile, before)
		}
	})

	t.Run("the owner was repaired without the file", func(t *testing.T) {
		s, _ := start(t)
		s.reports(s.forcedRunOf("first list"), nil, nil)
		s.prints(`grep -o '"owner".*' state/written.json`, `"owner": "first list"`)
		s.reports(s.forcedRunOf(""), []string{"remove unused SANDBOX/directory/theirs"}, nil)
		s.prints("ls directory", "")
	})
}

func TestAnInstalledFileOfAnOwnerThatNobodyNamedStaysAndOnlyAForcedRunPerformsTheOtherChanges(t *testing.T) {
	for _, content := range []string{"old", "new"} {
		for _, scenario := range []struct{ wantsTheFile, namesTheOwners bool }{{true, true}, {true, false}, {false, true}} {
			s := sandboxWithAFileOfTheSecondList(t)
			before := s.run(theirFile)
			changes := func(isForced bool) []runtypes.Change {
				return s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
					changes.WriteManagedFileInDirectory(managed("ours", "hello", "first list"))

					keep := []string{"ours"}

					if scenario.wantsTheFile {
						changes.WriteManagedFileInDirectory(managed("theirs", content, "first list"))

						keep = append(keep, "theirs")
					}

					if scenario.namesTheOwners {
						changes.RemoveOtherManagedFilesInDirectory(onlyTheFirstList(keep...))
					}

					changes.Force(isForced)
				})
			}

			_, _, err := s.runs(changes(false))
			s.refuses(err, withoutOwner)
			s.prints(theirFile, before)
			s.prints("ls directory", "theirs")

			s.reports(changes(true), []string{leftWithoutOwner, "create managed SANDBOX/directory/ours becomes hello"}, []string{theirsNotChanged})
			s.prints(theirFile, before)
			s.prints("cat directory/ours", "hello")

			s.run("rm directory/theirs")

			if _, _, err := s.runs(changes(false)); err != nil {
				t.Fatal(err)
			}

			want := "missing"
			if scenario.wantsTheFile {
				want = content
			}

			s.prints("cat directory/theirs 2> /dev/null || echo missing", want)
			s.prints("grep -c 'second list' state/written.json || true", "0")
		}
	}
}

func TestTheOrderOfTheCallsDecidesNothing(t *testing.T) {
	for first := range 4 {
		s := sandboxWithAFileOfTheSecondList(t)
		before := s.run(stateOfTheFile)
		changes := s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
			changes.WriteManagedFileInDirectory(managed("theirs", "new", "first list"))
			changes.LeaveFilesOf("second list", hintOfTheirs)
			changes.RemoveOtherManagedFilesInDirectory(onlyTheFirstList("theirs"))
			changes.Force(true)
		})

		s.reports(slices.Concat(changes[first:], changes[:first]), []string{leftTheirs}, []string{theirsNotChanged})
		s.prints(stateOfTheFile, before)
	}
}

func TestAnOwnerWhoseFilesStayAndMayBeRemovedInOneRunIsRefused(t *testing.T) {
	for _, isForced := range []bool{false, true} {
		for first := range 3 {
			s := sandboxWithAFileOfTheSecondList(t)
			before := s.run(stateOfTheFile)
			changes := s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
				changes.LeaveFilesOf("first list", hintOfTheirs)
				changes.RemoveOtherManagedFilesInDirectory(onlyTheFirstList())
				changes.Force(isForced)
			})

			_, _, err := s.runs(slices.Concat(changes[first:], changes[:first]))
			s.refuses(err, "the program leaves the files of first list and also names first list as an owner whose files it may remove")
			s.prints(stateOfTheFile, before)
		}
	}
}

func TestAnOwnerWhoseFilesStayNeedsAHint(t *testing.T) {
	s := newSandbox(t)

	_, _, err := s.runs(s.changesBelow("directory", func(changes *runtypes.SampleChanges) { changes.LeaveFilesOf("second list", "") }))
	s.refuses(err, "the hint for the files of second list is empty")
}

func TestARunThatOnlyWritesFilesRemovesNoOldFileOfTheSameOwner(t *testing.T) {
	s := sandboxWithAFileOfTheSecondList(t)

	for _, path := range []string{"old", "ours"} {
		s.reports(s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
			changes.WriteManagedFileInDirectory(managed(path, "hello", "first list"))
			changes.LeaveFilesOf("second list", hintOfTheirs)
		}), []string{"create managed SANDBOX/directory/" + path + " becomes hello"}, nil)
	}

	s.prints("ls directory", "old\nours\ntheirs")
	s.prints("grep -c checksum state/written.json", "3")
}

func TestAnEditedAndAMissingFileOfAnUnchangedOwnerKeepTheirState(t *testing.T) {
	s := newSandbox(t)

	if _, _, err := s.runs(s.changesBelow("directory", func(changes *runtypes.SampleChanges) {
		changes.WriteManagedFileInDirectory(managed("old", "hello", "first list"))

		for _, path := range []string{"edited", "missing", "theirs"} {
			changes.WriteManagedFileInDirectory(managed(path, "hello", "second list"))
		}
	})); err != nil {
		t.Fatal(err)
	}

	s.run("printf edited > directory/edited; rm directory/missing")

	s.reports(s.changesBelow("directory", func(changes *runtypes.SampleChanges) { leaveTheSecondList(changes) }),
		[]string{"remove unused SANDBOX/directory/old"}, nil)
	s.prints("cd directory && grep . *", "edited:edited\ntheirs:hello")
	s.prints("grep -c 'second list' state/written.json", "3")
}

func (s sandbox) nothingIsWanted() []runtypes.Change {
	return s.changesBelow("", func(changes *runtypes.SampleChanges) {
		changes.RemoveOtherManagedFilesInDirectory(onlyTheFirstList())
	})
}

func (s sandbox) writes(paths ...string) []runtypes.Change {
	return s.changesBelow("", func(changes *runtypes.SampleChanges) {
		for _, path := range paths {
			changes.WriteManagedFileInDirectory(managed(path, "hello", "first list"))
		}
	})
}

func TestARunThatRemovesTheLastInstalledFileRemovesTheStateToo(t *testing.T) {
	for given, left := range map[string]string{
		"true":                            "missing",
		"printf mine > state/notes":       "state state/lock state/notes",
		"printf mine > state/shell/notes": "state state/lock state/shell state/shell/notes",
	} {
		t.Run(given, func(t *testing.T) {
			s := newSandbox(t)
			if _, _, err := s.runs(s.writes("state/shell/code", "directory/file")); err != nil {
				t.Fatal(err)
			}

			s.run(given)
			s.reports(s.nothingIsWanted(), []string{"remove unused SANDBOX/directory/file", "remove unused SANDBOX/state/shell/code"}, nil)
			s.prints(contentOfTheState, left)
		})
	}
}

func TestAProgramThatRemovedItsStateCanChangeFilesAgain(t *testing.T) {
	s := newSandbox(t)

	run := runadapter.New(s.path("state"))
	defer run.Release()

	for _, changes := range [][]runtypes.Change{s.writes("directory/one"), s.nothingIsWanted(), s.writes("directory/two")} {
		checked, err := run.Check(context.Background(), changes)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := checked.Perform(context.Background()); err != nil {
			t.Fatal(err)
		}
	}

	s.prints("ls directory state", "directory:\ntwo\n\nstate:\nlock\nwritten.json")
}

func TestAFileOfAnUnchangedOwnerKeepsItsOwnerWhenAnotherOwnerWantsTheSameContentAndThenDropsTheFile(t *testing.T) {
	for _, scenario := range []struct{ directory, path, content string }{
		{"directory", "theirs", "old"},
		{"directory", "theirs", "edited"},
		{"", "directory/theirs", "old"},
		{"", "directory/theirs", "edited"},
	} {
		t.Run(scenario.path+" with the content "+scenario.content, func(t *testing.T) {
			s := sandboxWithAFileOfTheSecondList(t)
			s.run("printf " + scenario.content + " > directory/theirs")

			before := s.run(stateOfTheFile)
			wanted := slices.Concat(s.changesBelow(scenario.directory, func(changes *runtypes.SampleChanges) {
				changes.WriteManagedFileInDirectory(managed(scenario.path, "old", "first list"))
			}), s.onlyTheFirstListChanges())
			force := []runtypes.Change{runtypes.Force{IsForced: true}}

			_, _, err := s.runs(wanted)
			s.refuses(err, refusalOfTheirs)
			s.prints(stateOfTheFile, before)

			s.reports(slices.Concat(wanted, force), []string{leftTheirs}, []string{theirsNotChanged})
			s.prints(stateOfTheFile, before)

			dropped := s.changesBelow(scenario.directory, func(changes *runtypes.SampleChanges) { leaveTheSecondList(changes) })
			s.reports(slices.Concat(dropped, force), nil, nil)
			s.prints(stateOfTheFile, before)
		})
	}
}
