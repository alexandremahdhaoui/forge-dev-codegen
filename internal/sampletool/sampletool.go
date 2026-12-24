package sampletool

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

func Cell() portkinds.CommandCell {
	home := map[string]string{"directory": "homeDir"}
	crontab := map[string]string{"program": "crontabProgram"}
	repository := map[string]string{"program": "gitProgram", "repository": "repository"}

	return portkinds.CommandCell{
		Tool: "sample-tool",
		Parameters: []portkinds.Parameter{
			{Name: "homeDir", Format: cellmanifest.FormatDirectory},
			{Name: "repository", Format: cellmanifest.FormatDirectory},
			{Name: "crontabProgram", Format: cellmanifest.FormatProgram},
			{Name: "gitProgram", Format: cellmanifest.FormatProgram},
			{Name: "shellProgram", Format: cellmanifest.FormatProgram},
		},
		Commands: []portkinds.Command{{Name: "sample", Ports: []portkinds.CommandPort{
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

func Ports(t testing.TB) portkinds.CommandPorts {
	t.Helper()

	table, err := portkinds.Embedded()
	if err != nil {
		t.Fatalf("reading the embedded table: %v", err)
	}

	ports, err := table.ResolveCommands(portkinds.Rust, Cell())
	if err != nil {
		t.Fatalf("resolving the ports: %v", err)
	}

	return ports
}

func WriteFile(t testing.TB, file, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatalf("making the directory of %s: %v", file, err)
	}

	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", file, err)
	}
}

func RunCargo(t testing.TB, root string, args ...string) string {
	t.Helper()

	cmd := exec.Command("cargo", args...)
	cmd.Dir = root

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("cargo %s: %v\n%s", strings.Join(args, " "), err, out)
	}

	return string(out)
}
