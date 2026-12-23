package main

import "testing"

func TestTheCommandFileNeedsExactlyOneFileOfACrate(t *testing.T) {
	for want, args := range map[int][]string{
		2: {},
		1: {t.TempDir() + "/lib.rs"},
	} {
		if code := NewCLIHandlers().File(args); code != want {
			t.Errorf("the arguments %q need exit code %d, got %d", args, want, code)
		}
	}
}
