package cases_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"example.org/cases/everything/internal/adapter/runadapter"
	"example.org/cases/everything/internal/types/runtypes"
)

const (
	aRepositoryThatReadsTheInstalledSettings = `
		git init --quiet --bare --initial-branch main remote
		git init --quiet --bare --initial-branch main second
		git clone --quiet remote repository 2> /dev/null
		git -C repository commit --quiet --allow-empty --message one
		git -C repository push --quiet
		git -C repository config include.path "$PWD/.gitconfig"`
	aRepositoryWithATagAndASubmodule = `
		git init --quiet --bare --initial-branch main remote
		git -C remote config receive.advertisePushOptions true
		printf '#!/bin/sh\necho ${GIT_PUSH_OPTION_0-none} > options\n' > remote/hooks/pre-receive
		chmod +x remote/hooks/pre-receive
		git init --quiet --bare --initial-branch main inner
		git clone --quiet inner seed 2> /dev/null
		git -C seed commit --quiet --allow-empty --message one
		git -C seed push --quiet
		git clone --quiet remote repository 2> /dev/null
		cd repository
		git -c protocol.file.allow=always submodule --quiet add ../inner submodule
		git -C submodule commit --quiet --allow-empty --message hidden
		git add --all
		git commit --quiet --message one
		git tag --annotate --message hidden hidden
		mkdir -p .git/hooks
		printf '#!/bin/sh\necho started > hook\n' > .git/hooks/pre-push
		chmod +x .git/hooks/pre-push`
)

func TestAPushSendsOnlyItsBranchWithEverySettingOfTheUser(t *testing.T) {
	for _, setting := range []string{"push.followTags true", "push.recurseSubmodules on-demand", "push.pushOption hidden"} {
		t.Run(setting, func(t *testing.T) {
			s := newSandbox(t)
			s.run(aRepositoryWithATagAndASubmodule)
			s.run("git -C repository config " + setting)

			changes := runtypes.NewSampleChanges(runtypes.SampleSettings{Directory: s.path(""), Program: "git"})
			changes.GitPushInDirectory(runtypes.GitPush{
				Path: "repository", Commit: s.run("git -C repository rev-parse HEAD"), Address: s.path("remote"), Branch: "main",
			})

			run := runadapter.New(s.path("state"))
			defer run.Release()

			checked, err := run.Check(context.Background(), changes.List())
			if err != nil {
				t.Fatal(err)
			}

			if _, err := checked.Perform(context.Background()); err != nil {
				t.Fatal(err)
			}

			s.prints("git -C remote for-each-ref --format='%(refname)'", "refs/heads/main")
			s.prints("git -C inner log --format=%s main", "one")
			s.prints("cat remote/options", "none")
			s.prints("cat repository/hook", "started")
		})
	}
}

func TestARunThatInstallsAnotherAddressInTheSettingsOfGitSendsNothingAndTheNextRunShowsTheNewAddress(t *testing.T) {
	for _, scenario := range []struct{ name, address, base, replaced, real string }{
		{"another server", "SANDBOX/remote", "SANDBOX/second", "SANDBOX/remote", "SANDBOX/second"},
		{"ssh on a new computer", "file://SANDBOX/remote", "SANDBOX/", "file://SANDBOX/", "SANDBOX/remote"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s := newSandbox(t)
			s.run(aRepositoryThatReadsTheInstalledSettings)

			settings := runtypes.SampleSettings{Directory: s.path(""), Program: "git"}
			fetch := func() {
				request := runtypes.GitFetch{Path: "repository", Address: s.text(scenario.address), Branch: "main"}
				if _, err := runadapter.NewSampleReads(settings).GitFetchInDirectory(context.Background(), request); err != nil {
					t.Fatal(err)
				}
			}
			push := func(files ...runtypes.WriteManagedFile) (string, error) {
				changes := runtypes.NewSampleChanges(settings)
				for _, file := range files {
					changes.WriteManagedFileInDirectory(file)
				}

				changes.GitPushInDirectory(runtypes.GitPush{
					Path: "repository", Commit: s.run("git -C repository rev-parse HEAD"), Address: s.text(scenario.address), Branch: "main",
				})

				run := runadapter.New(s.path("state"))
				defer run.Release()

				checked, err := run.Check(context.Background(), changes.List())
				if err != nil {
					t.Fatal(err)
				}

				shown := checked.Show()
				_, err = checked.Perform(context.Background())

				return s.hidden(shown[len(shown)-1].Target), err
			}

			fetch()
			s.run("git -C repository commit --quiet --allow-empty --message two")

			installed := s.text("[url \"" + scenario.base + "\"]\n\tinsteadOf = " + scenario.replaced + "\n")

			shown, err := push(managed(".gitconfig", installed, "setup"))
			if want := "1 commit of repository, branch main to " + scenario.address; shown != want {
				t.Errorf("the list shows %q, want %q", shown, want)
			}

			s.refuses(err, "nothing was sent, because this run installed new settings of git, and git now pushes to "+scenario.real+" and no longer to "+scenario.address)
			s.prints("git -C remote log --format=%s main; git -C second for-each-ref", "one")
			s.prints("cat .gitconfig", strings.TrimSpace(installed))
			s.prints("git -C repository log --format=%s", "two\none")

			fetch()

			shown, err = push()
			if err != nil {
				t.Fatal(err)
			}

			if want := " of repository, branch main to " + scenario.real; !strings.HasSuffix(shown, want) {
				t.Errorf("the list shows %q, want %q at the end", shown, want)
			}

			s.prints(s.text("git -C "+scenario.real+" log --format=%s main"), "two\none")
		})
	}
}

func TestTwoPushesOfOneRunKeepTheirOwnAddressesAndOnlyThePushWithANewAddressSendsNothing(t *testing.T) {
	for _, addresses := range [][]string{{"SANDBOX/remote", "SANDBOX/second"}, {"SANDBOX/second", "SANDBOX/remote"}} {
		t.Run(addresses[0], func(t *testing.T) {
			s := newSandbox(t)
			s.run(aRepositoryThatReadsTheInstalledSettings)
			s.run("git init --quiet --bare --initial-branch main third")

			settings := runtypes.SampleSettings{Directory: s.path(""), Program: "git"}
			request := runtypes.GitFetch{Path: "repository", Address: s.path("remote"), Branch: "main"}

			if _, err := runadapter.NewSampleReads(settings).GitFetchInDirectory(context.Background(), request); err != nil {
				t.Fatal(err)
			}

			s.run("git -C repository commit --quiet --allow-empty --message two")

			changes := runtypes.NewSampleChanges(settings)
			changes.WriteManagedFileInDirectory(managed(".gitconfig", s.text("[url \"SANDBOX/third\"]\n\tinsteadOf = SANDBOX/second\n"), "setup"))

			for _, address := range addresses {
				changes.GitPushInDirectory(runtypes.GitPush{
					Path: "repository", Commit: s.run("git -C repository rev-parse HEAD"), Address: s.text(address), Branch: "main",
				})
			}

			run := runadapter.New(s.path("state"))
			defer run.Release()

			checked, err := run.Check(context.Background(), changes.List())
			if err != nil {
				t.Fatal(err)
			}

			_, err = checked.Perform(context.Background())
			s.refuses(err, "git now pushes to SANDBOX/third and no longer to SANDBOX/second")
			s.prints("git -C remote log --format=%s main", "two\none")
			s.prints("git -C second for-each-ref; git -C third for-each-ref", "")
		})
	}
}

func TestASignalWithoutANameIsShownWithItsNumberOnly(t *testing.T) {
	s := newSandbox(t)
	s.run(`printf '#!/bin/sh\nkill -34 $$\n' > program && chmod +x program`)

	reads := runadapter.NewSampleReads(runtypes.SampleSettings{Program: s.path("program")})

	answer, err := reads.ReadOutputOfProgram(context.Background(), runtypes.ReadProgramOutput{})
	if err == nil || !strings.HasSuffix(err.Error(), "/program ended with signal: 34") {
		t.Errorf("a program that ends with signal 34 gives %+v with the error %v", answer, err)
	}
}

const (
	everyFile          = "cd repository && find . -name .git -prune -o -type f -print | cut -c 3- | LC_ALL=C sort"
	filesOfARepository = `
		cd repository
		printf '*.key\nbuild/\n' > .gitignore
		mkdir -p files/dots/.d build
		printf one > files/dots/.d/tracked
		git add .
		git commit --quiet --message one
		git init --quiet --initial-branch main files/dots/.d
		printf one > files/dots/.d/new
		printf one > files/dots/.d/new.key
		printf one > build/file
		printf one > file
		printf one > .file.sample-tool-1798069249955111041`
)

func TestEveryFileOfARepositoryIsEitherInTheCommitOrInTheListOfTheFilesThatGitLeavesOut(t *testing.T) {
	s := newSandbox(t)
	s.run("git init --quiet --initial-branch main repository")
	s.run(filesOfARepository)

	reads := runadapter.NewSampleReads(runtypes.SampleSettings{Directory: s.path(""), Program: "git"})

	left, err := reads.GitReadSkippedFilesInDirectory(context.Background(), runtypes.GitReadSkippedFiles{Path: "repository"})
	if err != nil {
		t.Fatal(err)
	}

	built, err := reads.GitBuildCommitInDirectory(context.Background(), runtypes.GitBuildCommit{
		Path: "repository", Parent: "HEAD", Content: runtypes.CommitContent{WorkingDirectory: true}, Message: "two",
	})
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{".file.sample-tool-1798069249955111041", "build/file", "files/dots/.d/new.key"}; !slices.Equal(left, want) {
		t.Errorf("git leaves out %q, want %q", left, want)
	}

	files := slices.Sorted(maps.Keys(built.Files))
	files = append(files, left...)
	slices.Sort(files)
	s.prints(everyFile, strings.Join(files, "\n"))
}

func TestTheProgramThatStartsIsTheProgramThatTheCheckFoundInThePathOfTheCaller(t *testing.T) {
	for _, program := range []string{"uname", "only-for-the-caller"} {
		t.Run(program, func(t *testing.T) {
			s := newSandbox(t)
			s.run("mkdir directory")
			s.run(`printf '#!/bin/sh\necho caller > "${0%%/*}/said"\necho caller\n' > directory/` + program)
			s.run("chmod +x directory/" + program)

			settings := runtypes.SampleSettings{Program: program}
			environment := []runtypes.Variable{{Name: "PATH", Value: s.path("directory")}}

			answer, err := runadapter.NewSampleReads(settings).ReadOutputOfProgram(context.Background(), runtypes.ReadProgramOutput{Environment: environment})
			if err != nil || string(answer.Stdout) != "caller\n" {
				t.Errorf("reading the output gives %+v with the error %v", answer, err)
			}

			s.run("rm -f directory/said")

			changes := runtypes.NewSampleChanges(settings)
			changes.RunProgramProgram(runtypes.RunProgram{Environment: environment})

			run := runadapter.New(s.path("state"))
			defer run.Release()

			checked, err := run.Check(context.Background(), changes.List())
			if err != nil {
				t.Fatal(err)
			}

			if _, err := checked.Perform(context.Background()); err != nil {
				t.Errorf("starting the program gives %v", err)
			}

			s.prints("cat directory/said 2> /dev/null || echo never", "caller")
		})
	}
}
