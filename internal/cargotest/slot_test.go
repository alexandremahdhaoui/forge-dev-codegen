package cargotest

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestEveryMissingPlaceStartsWithACopyOfTheCompiledLibrariesAndWithoutTheBoxesOfARun(t *testing.T) {
	t.Parallel()

	prefix := filepath.Join(t.TempDir(), "package")
	compiled := time.Now().Add(-time.Hour).Truncate(time.Second)

	for _, file := range []string{"-0/debug/library", "-0/layer-check/types/library", "-0/tmp/box", "-2/debug/own"} {
		path := prefix + file
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := os.Chtimes(path, compiled, compiled); err != nil {
			t.Fatal(err)
		}
	}

	if err := fillMissing(prefix, prefix+"-0"); err != nil {
		t.Fatal(err)
	}

	for number := 1; number < places; number++ {
		place := prefix + "-" + strconv.Itoa(number)

		if number == 2 {
			if _, err := os.Stat(filepath.Join(place, "debug", "library")); err == nil {
				t.Error("a place that exists was overwritten")
			}

			continue
		}

		for _, file := range []string{"debug/library", "layer-check/types/library"} {
			info, err := os.Stat(filepath.Join(place, file))
			if err != nil {
				t.Fatal(err)
			}

			if !info.ModTime().Equal(compiled) {
				t.Errorf("%s in %s changed its time, so cargo compiles it again", file, place)
			}
		}

		if _, err := os.Stat(filepath.Join(place, "tmp")); err == nil {
			t.Errorf("%s holds the boxes of a run", place)
		}
	}
}

func TestASubtestSharesThePlaceOfItsParentSoThatNoTestWaitsForItself(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	ShareLibraries(t, parent)

	lock.Lock()
	held := taken[t.Name()].path
	lock.Unlock()

	t.Run("a subtest", func(t *testing.T) {
		lock.Lock()
		defer lock.Unlock()

		place, err := slotOf(t)
		if err != nil || place == nil || place.path != held {
			t.Fatalf("the subtest gets %+v and %v, want %s", place, err, held)
		}
	})
}
