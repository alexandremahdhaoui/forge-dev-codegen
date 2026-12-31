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

package hexrust_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const programWithConcreteFunctions = "testdata/paste"

func TestTheConcreteFunctionsOfAnAdapterRunBehindTheirPort(t *testing.T) {
	t.Parallel()

	root := programtest.Copy(t, programWithConcreteFunctions)
	programtest.Build(t, root)

	for _, arguments := range [][]string{
		{"test"},
		{"clippy", "--all-targets", "--", "-D", "warnings"},
		{"clippy", "--target", "x86_64-pc-windows-gnu", "--", "-D", "warnings"},
	} {
		if out, err := cargo(t, root, arguments...); err != nil {
			t.Fatalf("cargo %s: %v\n%s", strings.Join(arguments, " "), err, out)
		}
	}

	programtest.CheckLayers(t, root)

	place := t.TempDir()
	if err := os.CopyFS(filepath.Join(place, "sub"), os.DirFS("testdata/paste/src/driver/cli")); err != nil {
		t.Fatal(err)
	}

	for name, test := range map[string]struct {
		arguments []string
		code      int
		want      string
	}{
		"every type of a function": {
			[]string{"sort", "--text=a title", "--words=two", "--words=one"},
			0,
			"a title one two Some(\"a note\") [114, 97, 119] true 9223372036854775807 2 {\"colour\": \"red\"} Some(Calm) 0.5\n",
		},
		"a setting of the adapter": {
			[]string{"sort", "--text=a", "--words=a", "--words=b", "--words=c"},
			1,
			"paste: keeping more than 2 words with pencil\n",
		},
		"a setting without a value": {
			[]string{"sort", "--text=a", "--notebook-memory-pen="}, 1, "the value is empty",
		},
		"a changed setting of the adapter": {
			[]string{"sort", "--text=a", "--words=c", "--words=b", "--words=a", "--notebook-memory-word-limit=3"},
			0,
			"a a b c ",
		},
		"a setting that open refuses": {
			[]string{"sort", "--text=a", "--notebook-memory-word-limit=-1"},
			1,
			"paste: building the notebook_memory adapter of paste: reading the word limit: ",
		},
		"an adapter of this system": {
			[]string{"count", "sub", "--directory-facts-linux-root=" + place},
			0,
			filepath.Join(place, "sub") + " holds 2 entries\n",
		},
		"a directory below the current one": {
			[]string{"count", "sub", "--directory-facts-linux-root=."}, 0, filepath.Join(place, "sub") + " holds 2 entries\n",
		},
		"the default of a directory": {
			[]string{"count", "sub"}, 0, filepath.Join(place, "sub") + " holds 2 entries\n",
		},
		"the default of a setting that the adapter names": {
			[]string{"count", "sub", "--home-dir=" + place + "/sub/.."}, 0, filepath.Join(place, "sub") + " holds 2 entries\n",
		},
		"an adapter of another system": {
			[]string{"version"}, 1, "paste: building the adapter clipboard_version_windows: it runs only on windows\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			command := exec.Command(builtBinary(root, "paste"), test.arguments...)
			command.Env, command.Dir = []string{"HOME=" + place}, place

			out, _ := command.CombinedOutput()
			if code := command.ProcessState.ExitCode(); code != test.code || !strings.Contains(string(out), test.want) {
				t.Fatalf("the program ends with %d, want %d and the text %q\n%s", code, test.code, test.want, out)
			}
		})
	}

	command := exec.Command(builtBinary(root, "paste"), "count", "sub", "--directory-facts-linux-root="+place)
	command.Env = []string{"PATH=/usr/bin"}

	if out, err := command.CombinedOutput(); err != nil || string(out) != filepath.Join(place, "sub")+" holds 2 entries\n" {
		t.Errorf("a command needs no home directory when a flag names the directory of its adapter, got %q and %v", out, err)
	}

	programtest.Change(t, root, "controllers.yaml", ownDirectory, sharedDirectory)
	programtest.Change(t, root, facts+"open.rs", "config.root", "config.directory")
	programtest.Build(t, root)

	if out, err := cargo(t, root, "build"); err != nil {
		t.Fatalf("building with the directory of the program: %v\n%s", err, out)
	}

	for arguments, want := range map[string]string{
		"count sub --home-dir=" + place:                   filepath.Join(place, "sub") + " holds 2 entries\n",
		"count sub --directory-facts-linux-root=" + place: "--directory-facts-linux-root",
	} {
		command := exec.Command(builtBinary(root, "paste"), strings.Fields(arguments)...)
		command.Env = []string{"PATH=/usr/bin"}

		if out, err := command.CombinedOutput(); !strings.Contains(string(out), want) || (err == nil) != strings.HasPrefix(want, place) {
			t.Errorf("paste %s gives %q and %v, want %q", arguments, out, err, want)
		}
	}
}
