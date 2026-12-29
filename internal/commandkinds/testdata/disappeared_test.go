package runadapter

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAFileAndADirectoryThatDisappearAfterTheListAreRefused(t *testing.T) {
	root := t.TempDir()
	ending := " disappeared while the command read the directory, start the command again"

	_, _, err := yamlFile(root, "deep/laptop.yaml")
	if want := filepath.Join(root, "deep/laptop.yaml") + ending; err == nil || err.Error() != want {
		t.Errorf("the lost file gives %v, want %s", err, want)
	}

	_, err = entriesOf(root, "deep", root)
	if want := filepath.Join(root, "deep") + ending; err == nil || err.Error() != want {
		t.Errorf("the lost directory gives %v, want %s", err, want)
	}
}

func TestAFileThatBecomesASymlinkAfterTheListIsRefused(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink("secret.yaml", filepath.Join(root, "laptop.yaml")); err != nil {
		t.Fatal(err)
	}

	_, _, err := yamlFile(root, "laptop.yaml")
	if want := filepath.Join(root, "laptop.yaml") + " is a symlink, and a file is needed there, move the symlink away and start the command again"; err == nil || err.Error() != want {
		t.Errorf("the symlink gives %v, want %s", err, want)
	}
}
