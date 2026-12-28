// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package drift_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/drift"
)

const forgeYAML = `name: probe
artifactStorePath: .forge/artifact-store.yaml
envFile: .envrc
`

func TestCompareAnswersNothingWhenEveryDigestIsUnchanged(t *testing.T) {
	before := map[string]string{"a": "1", "b": "2"}
	after := map[string]string{"a": "1", "b": "2"}

	if got := drift.Compare(before, after); len(got) != 0 {
		t.Fatalf("expected no finding, got %v", got)
	}
}

func TestCompareNamesEveryChangeInPathOrder(t *testing.T) {
	before := map[string]string{"gone.rs": "1", "same.rs": "2", "stale.rs": "3"}
	after := map[string]string{"fresh.rs": "9", "same.rs": "2", "stale.rs": "4"}

	want := []drift.Finding{
		{Path: "fresh.rs", Change: drift.Written},
		{Path: "gone.rs", Change: drift.Removed},
		{Path: "stale.rs", Change: drift.Rewritten},
	}

	got := drift.Compare(before, after)

	if len(got) != len(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("at %d expected %v, got %v", i, want[i], got[i])
		}
	}
}

func TestResolveForgeRunsTheWorkspaceCheckoutWhenTheBuildRecordsNoForgeVersion(t *testing.T) {
	stubForgeOnPath(t, "echo forge version v0.1.0")

	resolved, err := drift.ResolveForge("")
	if err != nil {
		t.Fatalf("resolving a forge for a workspace build: %v", err)
	}

	want := []string{"go", "run", "github.com/alexandremahdhaoui/forge/cmd/forge"}

	if strings.Join(resolved.Argv, " ") != strings.Join(want, " ") {
		t.Fatalf("expected %v, got %v", want, resolved.Argv)
	}

	if resolved.Source != "workspace" {
		t.Fatalf("expected the workspace source, got %q", resolved.Source)
	}
}

func TestResolveForgeRunsTheForgeOfAReleaseWhoseGateStillNamesTheReleaseBefore(t *testing.T) {
	stub := stubForgeOnPath(t, "echo forge version v0.63.0")

	resolved, err := drift.ResolveForge("v0.62.0")
	if err != nil {
		t.Fatalf("expected the forge of the caller to run, got %v", err)
	}

	if resolved.Argv[0] != stub {
		t.Fatalf("expected the resolved path %q, got %v", stub, resolved.Argv)
	}

	if resolved.Version != "v0.63.0" {
		t.Fatalf("expected the version the forge reports, got %q", resolved.Version)
	}
}

func TestResolveForgeRefusesAForgeThatNamesNoVersion(t *testing.T) {
	stubForgeOnPath(t, "echo hello from somewhere else")

	_, err := drift.ResolveForge("v0.49.0")
	if err == nil {
		t.Fatal("expected a forge that names no version to be refused")
	}

	if !strings.Contains(err.Error(), "names no version") {
		t.Fatalf("expected the refusal to say so, got %v", err)
	}

	if !strings.Contains(err.Error(), "hello from somewhere else") {
		t.Fatalf("expected what it answered in the refusal, got %v", err)
	}
}

func TestResolveForgeWrapsAForgeThatCannotAnswerItsVersion(t *testing.T) {
	stubForgeOnPath(t, "echo cannot start >&2; exit 4")

	_, err := drift.ResolveForge("v0.49.0")
	if err == nil {
		t.Fatal("expected a forge that cannot answer to be an error")
	}

	if !strings.Contains(err.Error(), "asking the") {
		t.Fatalf("expected the action in the message, got %v", err)
	}

	if !strings.Contains(err.Error(), "cannot start") {
		t.Fatalf("expected the output in the message, got %v", err)
	}
}

func TestResolveForgeAsksForTheVersionOutsideEveryRepositorySoAnUnstampedForgeCannotBorrowTheTagsAround(t *testing.T) {
	stubForgeOnPath(t, `printf 'forge version %s\n' "$(git describe --tags --always 2>/dev/null || echo dev)"`)

	t.Chdir(repositoryTagged(t, "v0.49.0"))

	assertAForgeWithoutAVersionReportsDev(t)
}

func assertAForgeWithoutAVersionReportsDev(t *testing.T) {
	t.Helper()

	resolved, err := drift.ResolveForge("v0.49.0")
	if err != nil {
		t.Fatalf("resolving a forge without a version of its own: %v", err)
	}

	if resolved.Version != "dev" {
		t.Fatalf("expected no version borrowed from a repository, got %q", resolved.Version)
	}
}

func TestResolveForgeAsksForTheVersionUnderACeilingSoATemporaryDirectoryInsideARepositoryBorrowsNoTag(t *testing.T) {
	stubForgeOnPath(t, `printf 'forge version %s\n' "$(git describe --tags --always 2>/dev/null || echo dev)"`)

	t.Setenv("TMPDIR", repositoryTagged(t, "v0.49.0"))

	assertAForgeWithoutAVersionReportsDev(t)
}

func TestResolveForgeAsksForTheVersionWithNoExportedGitDirectorySoAHookCannotLendItsRepository(t *testing.T) {
	stubForgeOnPath(t, `printf 'forge version %s\n' "$(git describe --tags --always 2>/dev/null || echo dev)"`)

	repository := repositoryTagged(t, "v0.49.0")

	t.Setenv("GIT_DIR", filepath.Join(repository, ".git"))
	t.Setenv("GIT_WORK_TREE", repository)

	assertAForgeWithoutAVersionReportsDev(t)
}

func TestResolveForgeWrapsATemporaryDirectoryItCannotMake(t *testing.T) {
	stubForgeOnPath(t, "echo forge version v0.49.0")

	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "no-such-directory"))

	_, err := drift.ResolveForge("v0.49.0")
	if err == nil {
		t.Fatal("expected a temporary directory that cannot be made to be an error")
	}

	if !strings.Contains(err.Error(), "making an empty directory to ask the") {
		t.Fatalf("expected the action in the message, got %v", err)
	}
}

func TestResolveForgeWrapsARefNothingOnThePathResolves(t *testing.T) {
	t.Setenv("FORGE_RUN_LOCAL_ENABLED", "")
	t.Setenv("PATH", t.TempDir())

	_, err := drift.ResolveForge("v0.49.0")
	if err == nil {
		t.Fatal("expected an unresolvable forge to be an error")
	}

	if !strings.Contains(err.Error(), "resolving the forge that rebuilds: nothing resolves forge: not on PATH") {
		t.Fatalf("expected the action and the missing forge in the message, got %v", err)
	}
}

func TestCheckAnswersNothingWhenTheBuildWritesNothing(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, "exit 0")

	findings := checkOK(t, root)

	if len(findings) != 0 {
		t.Fatalf("expected no finding, got %v", findings)
	}
}

func TestCheckReadsTheCurrentDirectoryWhenNoRootDirectoryIsNamed(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, "printf 'changed\\n' > zz_generated.rs")

	t.Chdir(root)

	comparison, err := checkWithTheStub("")
	if err != nil {
		t.Fatalf("checking the current directory: %v", err)
	}

	assertOneFinding(t, comparison.Findings, "zz_generated.rs", drift.Rewritten)
}

func TestCheckNamesAFileTheBuildWroteOverAsRewritten(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, "printf 'changed\\n' > zz_generated.rs")

	assertOneFinding(t, checkOK(t, root), "zz_generated.rs", drift.Rewritten)
}

func TestCheckNamesAFileTheBuildCreatedAndTheRepoDoesNotIgnoreAsWritten(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, "printf 'new\\n' > zz_generated_extra.rs")

	assertOneFinding(t, checkOK(t, root), "zz_generated_extra.rs", drift.Written)
}

func TestCheckSaysNothingAboutAFileTheRepoGitignores(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, "mkdir -p build && printf 'binary\\n' > build/probe")

	findings := checkOK(t, root)

	if len(findings) != 0 {
		t.Fatalf("expected no finding, got %v", findings)
	}
}

func TestCheckNamesAFileTheBuildDeletedAsRemoved(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, "rm zz_generated.rs")

	assertOneFinding(t, checkOK(t, root), "zz_generated.rs", drift.Removed)
}

func TestCheckNamesAFileEditedBeforeTheGateOnlyWhenTheBuildWritesOverIt(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, "printf 'generated\\n' > zz_generated.rs")

	write(t, filepath.Join(root, "zz_generated.rs"), "edited by hand\n")

	assertOneFinding(t, checkOK(t, root), "zz_generated.rs", drift.Rewritten)
}

func TestCheckSaysNothingAboutAFileEditedBeforeTheGateThatTheBuildLeavesAlone(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, "exit 0")

	write(t, filepath.Join(root, "zz_generated.rs"), "edited by hand\n")

	findings := checkOK(t, root)

	if len(findings) != 0 {
		t.Fatalf("expected no finding, got %v", findings)
	}
}

func TestCheckLeavesTheArtifactStoreToForgeAndIgnoresWhatForgePrintsAboutASkippedBuild(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, `test -e .forge/artifact-store.yaml || { echo no store >&2; exit 1; }
echo "⏭  Skipping probe (unchanged)" >&2
printf 'artifacts:\n  - written by forge\n' > .forge/artifact-store.yaml`)

	if findings := checkOK(t, root); len(findings) != 0 {
		t.Fatalf("expected no finding, got %v", findings)
	}

	if got := read(t, filepath.Join(root, ".forge", "artifact-store.yaml")); got != "artifacts:\n  - written by forge\n" {
		t.Fatalf("expected the store that forge wrote, got %q", got)
	}
}

func TestASecondCheckOfTheSameRepositoryIsRefusedAndNeverPassesOnTheFilesOfTheFirst(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, `printf 'changed\n' > zz_generated.rs
touch .forge/first-wrote
for turn in $(seq 1000); do test -e .forge/second-ended && break; sleep 0.01; done`)

	type answer struct {
		comparison drift.Comparison
		err        error
	}

	first := make(chan answer, 1)

	go func() {
		comparison, err := checkWithTheStub(root)
		first <- answer{comparison, err}
	}()

	for !exists(filepath.Join(root, ".forge", "first-wrote")) {
		select {
		case ended := <-first:
			t.Fatalf("expected the first check to wait for the second one, got %v and the error %v", ended.comparison.Findings, ended.err)
		case <-time.After(5 * time.Millisecond):
		}
	}

	second, err := checkWithTheStub(root)
	if err == nil || !strings.Contains(err.Error(), "another run of generated-drift works in") {
		t.Errorf("expected the second check to be refused, got %v and the error %v", second.Findings, err)
	}

	write(t, filepath.Join(root, ".forge", "second-ended"), "")

	answered := <-first
	if answered.err != nil {
		t.Fatalf("checking %q first: %v", root, answered.err)
	}

	assertOneFinding(t, answered.comparison.Findings, "zz_generated.rs", drift.Rewritten)

	if findings := checkOK(t, root); len(findings) != 0 {
		t.Fatalf("expected a check after the first one to run, got %v", findings)
	}
}

func TestCheckWrapsAFailedBuildWithTheRootDirectoryAndTheBuildOutput(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, "echo hexagonal-rust exploded >&2; exit 1")

	_, err := checkWithTheStub(root)
	if err == nil {
		t.Fatal("expected a failed build to be an error")
	}

	if !strings.Contains(err.Error(), "running forge build in") {
		t.Fatalf("expected the action in the message, got %v", err)
	}

	if !strings.Contains(err.Error(), root) {
		t.Fatalf("expected the root directory in the message, got %v", err)
	}

	if !strings.Contains(err.Error(), "hexagonal-rust exploded") {
		t.Fatalf("expected the build output in the message, got %v", err)
	}
}

func TestCheckNamesTheForgeItRanWhenTheBuildFails(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, "exit 1")

	_, err := checkWithTheStub(root)
	if err == nil {
		t.Fatal("expected a failed build to be an error")
	}

	if !strings.Contains(err.Error(), "go run github.com/alexandremahdhaoui/forge/cmd/forge") {
		t.Fatalf("expected the forge it ran in the message, got %v", err)
	}

	if !strings.Contains(err.Error(), "workspace") {
		t.Fatalf("expected the source in the message, got %v", err)
	}
}

func TestCheckLeavesAKeyOfForgeYamlThatOnlyANewerForgeKnowsToThisForge(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, "exit 0")

	write(t, filepath.Join(root, "forge.yaml"), forgeYAML+"brandNew: true\n")

	if findings := checkOK(t, root); len(findings) != 0 {
		t.Fatalf("expected no finding, got %v", findings)
	}
}

func TestCheckRefusesARootDirectoryGitDoesNotKnow(t *testing.T) {
	root := t.TempDir()

	write(t, filepath.Join(root, "forge.yaml"), forgeYAML)

	_, err := checkWithTheStub(root)
	if err == nil {
		t.Fatal("expected a directory outside a git repository to be refused")
	}

	if !strings.Contains(err.Error(), "listing the files git shows in") {
		t.Fatalf("expected the action in the message, got %v", err)
	}
}

func TestCheckWrapsAFailureToListTheFilesAfterTheBuild(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, "rm -rf .git")

	_, err := checkWithTheStub(root)
	if err == nil {
		t.Fatal("expected a build that unmakes the git repository to be an error")
	}

	if !strings.Contains(err.Error(), "listing the files git shows in") {
		t.Fatalf("expected the action in the message, got %v", err)
	}
}

func TestCheckWrapsAFileItCannotOpenToDigestWithItsPath(t *testing.T) {
	root := repoWithStubbedWorkspaceForge(t, "exit 0")

	secret := filepath.Join(root, "zz_generated_secret.rs")

	write(t, secret, "generated\n")
	sealFile(t, secret)

	_, err := checkWithTheStub(root)
	if err == nil {
		t.Fatal("expected a file that cannot be opened to be an error")
	}

	if !strings.Contains(err.Error(), "to digest it") {
		t.Fatalf("expected the action in the message, got %v", err)
	}

	if !strings.Contains(err.Error(), secret) {
		t.Fatalf("expected the path in the message, got %v", err)
	}
}

func checkWithTheStub(root string) (drift.Comparison, error) {
	stub, err := drift.ResolveForge("")
	if err != nil {
		return drift.Comparison{}, err
	}

	return drift.Check(drift.Options{RootDir: root, Forge: stub})
}

func checkOK(t *testing.T, root string) []drift.Finding {
	t.Helper()

	comparison, err := checkWithTheStub(root)
	if err != nil {
		t.Fatalf("checking %q: %v", root, err)
	}

	return comparison.Findings
}

func assertOneFinding(t *testing.T, findings []drift.Finding, path, change string) {
	t.Helper()

	if len(findings) != 1 {
		t.Fatalf("expected one finding, got %v", findings)
	}

	if findings[0].Path != path || findings[0].Change != change {
		t.Fatalf("expected %s: %s, got %v", path, change, findings[0])
	}
}

func repoWithStubbedWorkspaceForge(t *testing.T, body string) string {
	t.Helper()

	root := t.TempDir()

	write(t, filepath.Join(root, "forge.yaml"), forgeYAML)
	write(t, filepath.Join(root, ".gitignore"), "/.forge/\n/build/\n")
	write(t, filepath.Join(root, "zz_generated.rs"), "generated\n")
	write(t, filepath.Join(root, ".forge", "artifact-store.yaml"), "artifacts: []\n")

	git(t, root, "init")
	git(t, root, "add", "forge.yaml", ".gitignore", "zz_generated.rs")

	stubBinaryOnPath(t, "go", body)

	return root
}

func stubForgeOnPath(t *testing.T, body string) string {
	t.Helper()

	return stubBinaryOnPath(t, "forge", body)
}

func stubBinaryOnPath(t *testing.T, name, body string) string {
	t.Helper()

	bin := t.TempDir()
	path := filepath.Join(bin, name)

	write(t, path, "#!/bin/sh\n"+body+"\n")

	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatalf("making the stubbed %s runnable: %v", name, err)
	}

	t.Setenv("FORGE_RUN_LOCAL_ENABLED", "")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	return path
}

func repositoryTagged(t *testing.T, tag string) string {
	t.Helper()

	root := t.TempDir()

	git(t, root, "init")
	git(t, root, "-c", "user.email=probe@example", "-c", "user.name=probe", "commit", "--allow-empty", "-m", tag)
	git(t, root, "tag", "-a", tag, "-m", tag)

	return root
}

func git(t *testing.T, root string, args ...string) {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = root

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("running git %v in %q: %v: %s", args, root, err, out)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("creating the directory of %q: %v", path, err)
	}

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %q: %v", path, err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %q: %v", path, err)
	}

	return string(content)
}

func exists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}

func sealFile(t *testing.T, path string) {
	t.Helper()

	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatalf("sealing %q: %v", path, err)
	}

	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
}
