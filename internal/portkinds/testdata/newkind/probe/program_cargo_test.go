package probe

import (
	"os"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func TestTheProgramOfTheNewKindsPassesItsVectors(t *testing.T) {
	root := programtest.Copy(t, os.Getenv("NEW_KIND_PROGRAM"))
	programtest.Build(t, root)
	target := t.TempDir()

	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")
	programtest.MustCargo(t, root, target, "test")
}
