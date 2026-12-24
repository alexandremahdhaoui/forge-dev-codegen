package portkinds

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func toolCell() CommandCell {
	home := map[string]string{"directory": "homeDir"}
	crontab := map[string]string{"program": "crontabProgram"}
	repository := map[string]string{"program": "gitProgram", "repository": "repository"}

	return CommandCell{
		Tool: sampleTool,
		Parameters: []Parameter{
			{Name: "homeDir", Format: FormatDirectory},
			{Name: "repository", Format: FormatDirectory},
			{Name: "crontabProgram", Format: FormatProgram},
			{Name: "gitProgram", Format: FormatProgram},
			{Name: "shellProgram", Format: FormatProgram},
		},
		Commands: []Command{{Name: "sample", Ports: []CommandPort{
			{Kind: "readFile", Settings: home},
			{Kind: "readCronTable", Settings: crontab},
			{Kind: "writeFile", Settings: home},
			{Kind: "writeManagedFile", Settings: home},
			{Kind: "removeManagedFile", Settings: home},
			{Kind: "gitClone", Settings: map[string]string{"directory": "homeDir", "program": "gitProgram"}},
			{Kind: "writeCronTable", Settings: crontab},
			{Kind: "gitFetch", Settings: repository},
			{Kind: "gitBuildCommit", Settings: repository},
			{Kind: "gitBuildMerge", Settings: repository},
			{Kind: "gitMoveBranch", Settings: repository},
			{Kind: "gitPush", Settings: repository},
			{Kind: "runProgram", Settings: map[string]string{"program": "shellProgram"}},
		}}},
	}
}

func writeToolCrate(t *testing.T) string {
	t.Helper()

	ports := resolved(t, toolCell())
	ports.withSteps = true

	files, err := ports.RustFiles(sampleHeader, "crate::")
	if err != nil {
		t.Fatalf("rendering the test tool: %v", err)
	}

	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("testdata/functions/tool")); err != nil {
		t.Fatalf("copying the test tool: %v", err)
	}

	if err := os.Chmod(filepath.Join(root, "tests", "support", "fake-crontab"), 0o755); err != nil {
		t.Fatalf("making the crontab of the tests a program: %v", err)
	}

	modules := map[string]string{}

	for _, file := range files {
		writeFile(t, filepath.Join(root, "src", file.Layer, file.Alias+".rs"), file.Content)
		modules[file.Layer] += "pub mod " + file.Alias + ";\n"
	}

	for layer, content := range modules {
		writeFile(t, filepath.Join(root, "src", layer, "mod.rs"), content)
	}

	writeFile(t, filepath.Join(root, "Cargo.toml"), functionManifest(ports)+"\n[profile.dev]\ndebug = false\n")

	return root
}

func reportOf(t *testing.T, out string) {
	t.Helper()

	for _, line := range strings.Split(out, "\n") {
		if _, report, found := strings.Cut(line, "REPORT "); found {
			t.Log(report)
		}
	}

	if !strings.Contains(out, "test result: ok.") || strings.Contains(out, " 0 passed") {
		t.Fatalf("cargo never reported a passed test\n%s", out)
	}
}

func TestARunNeverLosesAnEditAndEndsBeforeOrAfterWhateverStopsIt(t *testing.T) {
	root := writeToolCrate(t)

	for _, name := range []string{"files", "sync", "restore"} {
		t.Run(name, func(t *testing.T) {
			reportOf(t, runCargo(t, root, "test", "--test", name, "--", "--nocapture", "--test-threads=1"))
		})
	}

	t.Run("disk", func(t *testing.T) {
		if out, err := exec.Command("unshare", "-rm", "mount", "-t", "tmpfs", "tmpfs", t.TempDir()).CombinedOutput(); err != nil {
			t.Fatalf("the test of a full disk mounts a small disk with unshare -rm, and this machine refuses it, "+
				"allow user namespaces and mounts for the test program: %v\n%s", err, out)
		}

		runCargo(t, root, "test", "--no-run", "--test", "disk")

		cmd := exec.Command("unshare", "-rm", "cargo", "test", "--test", "disk", "--", "--ignored", "--nocapture")
		cmd.Dir = root

		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("filling a small disk: %v\n%s", err, out)
		}

		reportOf(t, string(out))
	})
}
