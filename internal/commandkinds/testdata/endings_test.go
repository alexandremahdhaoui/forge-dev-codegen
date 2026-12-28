package runadapter

import (
	"syscall"
	"testing"
)

func TestTheEndOfAProgramHasTheTextOfTheRustStandardLibrary(t *testing.T) {
	const coreDumped = 0x80

	for status, want := range map[syscall.WaitStatus]string{
		3 << 8:         "exit status: 3",
		9:              "signal: 9 (SIGKILL)",
		34:             "signal: 34",
		6 | coreDumped: "signal: 6 (SIGABRT) (core dumped)",
	} {
		if got := textOf(status); got != want {
			t.Errorf("the status %#x gives %q, want %q", uint32(status), got, want)
		}
	}
}
