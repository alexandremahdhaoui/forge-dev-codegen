package runadapter

import (
	"fmt"
	"os"
	"strconv"
	"syscall"
)

var (
	count      int
	openEditor *os.File
)

func beforeStep(action string) error {
	count++

	if openEditor == nil && os.Getenv("EDIT") == "through an open file" {
		openEditor, _ = os.OpenFile(os.Getenv("EDITED_FILE"), os.O_WRONLY|os.O_APPEND, 0)
	}

	if os.Getenv("TRACE") != "" {
		fmt.Println("step", action)
	}

	switch strconv.Itoa(count) {
	case os.Getenv("KILL_AT"):
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		select {}
	case os.Getenv("FAIL_AT"):
		return fmt.Errorf("injected failure at step %d", count)
	case os.Getenv("EDIT_AT"):
		return edit(os.Getenv("EDITED_FILE"))
	}

	return nil
}

func edit(file string) error {
	const text = "edit of a person"

	switch os.Getenv("EDIT") {
	case "through an open file":
		_, err := openEditor.WriteString(text)

		return err
	case "in place":
		return os.WriteFile(file, []byte(text), 0o644)
	case "symlink":
		_ = os.Rename(file, file+".aside")

		return os.Symlink(os.Getenv("OUTSIDE"), file)
	}

	aside := file + ".of_the_editor"
	if err := os.WriteFile(aside, []byte(text), 0o644); err != nil {
		return err
	}

	return os.Rename(aside, file)
}
