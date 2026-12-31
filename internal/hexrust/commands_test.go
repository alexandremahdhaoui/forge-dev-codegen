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
	"maps"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	mainOfTheTool = "src/bin/zz_generated_memo.rs"
	commands      = "src/driver/cli/cli.yaml"
)

func toolWith(t *testing.T, changes ...[3]string) (map[string]string, error) {
	t.Helper()

	return programtest.GenerateRoot(t, copyOfTheTool(t, changes...))
}

func copyOfTheTool(t *testing.T, changes ...[3]string) string {
	t.Helper()

	root := t.TempDir()

	for _, file := range []string{
		"Cargo.toml", "controllers.yaml", "wiring.yaml", "forge-dev.yaml", "api/memo.v1.yaml",
		"src/driver/cli/forge-dev.yaml", commands, "src/driver/rest/forge-dev.yaml",
	} {
		programtest.Write(t, root, file, programtest.Read(t, "../../demo/memo", file))
	}

	for _, change := range changes {
		programtest.Change(t, root, change[0], change[1], change[2])
	}

	for _, cell := range []string{"driver/cli", "driver/rest"} {
		files, err := programtest.GenerateCell(t, root, cell)
		if err != nil {
			t.Fatalf("generating %s: %v", cell, err)
		}

		for path, content := range files {
			programtest.Write(t, root, path, content)
		}
	}

	return root
}

func functionOf(t *testing.T, files map[string]string, command string) string {
	t.Helper()

	_, body, found := strings.Cut(files[mainOfTheTool], "fn run_"+command+"(")
	if !found {
		t.Fatalf("main has no function for the command %s\n%s", command, files[mainOfTheTool])
	}

	body, _, _ = strings.Cut(body, "\n}\n")

	return body
}

func TestAToolWithAServerGetsTheCommandServeAndEachCommandGetsItsOwnKeys(t *testing.T) {
	files, err := toolWith(t)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"      x-commands:\n      - preview\n      - show\n      - write\n      - serve\n",
		"        memoDir:\n          default: '{homeDir}/memos'\n          description: Directory that holds the memos\n          minLength: 1\n          type: string\n" +
			"          x-commands:\n          - preview\n          - show\n          - write\n          x-env: MEMO_MEMO_DIR\n          x-general: true\n",
		"        text:\n          description: Text of the memo\n          type: string\n          x-commands:\n          - preview\n          - write\n",
		"          x-env: MEMO_REST_ADDR\n          x-flag: rest-addr\n          x-listen-protocol: TCP\n",
	} {
		if !strings.Contains(files[hexrust.ConfigSpecFile], want) {
			t.Errorf("the config spec misses\n%s\n%s", want, files[hexrust.ConfigSpecFile])
		}
	}

	for _, want := range []string{`"show" => run_show(arguments),`, `"serve" => end_after_a_crash(run_serve(arguments)).await,`, `memo::config::MemoShowConfig::load(arguments)`} {
		if !strings.Contains(files[mainOfTheTool], want) {
			t.Errorf("main misses %s\n%s", want, files[mainOfTheTool])
		}
	}
}

func TestACommandBuildsOnlyTheControllerThatItCalls(t *testing.T) {
	files, err := toolWith(t)
	if err != nil {
		t.Fatal(err)
	}

	for command, test := range map[string]struct{ has, lacks []string }{
		"show":    {[]string{"ShowControllerWithPorts", "MemoSqlite", "StateControllerImpl"}, []string{"WriteControllerWithPorts", "MemoControllerWithPorts"}},
		"write":   {[]string{"WriteControllerWithPorts", "WriteSaveChangesImpl", ".perform(&input, force)"}, []string{"MemoSqlite", "ShowControllerWithPorts"}},
		"preview": {[]string{"WriteControllerWithPorts", ".preview(&input)"}, []string{"force", "MemoSqlite"}},
		"serve":   {[]string{"MemoControllerWithPorts"}, []string{"ShowControllerWithPorts", "WriteControllerWithPorts", "StateControllerImpl", "memo_dir"}},
	} {
		body := functionOf(t, files, command)

		for _, want := range test.has {
			if !strings.Contains(body, want) {
				t.Errorf("the command %s misses %s\n%s", command, want, body)
			}
		}

		for _, unwanted := range test.lacks {
			if strings.Contains(body, unwanted) {
				t.Errorf("the command %s holds %s\n%s", command, unwanted, body)
			}
		}
	}
}

func TestASettingThatAControllerReadsIsAKeyOfItsCommandsOnly(t *testing.T) {
	files, err := toolWith(t,
		[3]string{"controllers.yaml", "types:\n", "  memoLimit:\n    type: integer\n    default: 80\n    description: Characters of a memo\ntypes:\n"},
		[3]string{"controllers.yaml", "          directory: memoDir\n      - MemoStore\n", "          directory: memoDir\n      - MemoStore\n      - name: MemoLimit\n        kind: readConfig\n        adapters:\n          - setting\n        spec:\n          setting: memoLimit\n"},
	)
	if err != nil {
		t.Fatal(err)
	}

	want := "        memoLimit:\n          default: 80\n          description: Characters of a memo\n          type: integer\n          x-commands:\n          - show\n          x-env: MEMO_MEMO_LIMIT\n          x-general: true\n"
	if !strings.Contains(files[hexrust.ConfigSpecFile], want) {
		t.Errorf("the config spec misses\n%s\n%s", want, files[hexrust.ConfigSpecFile])
	}

	for command, reads := range map[string]bool{"show": true, "write": false, "serve": false} {
		if body := functionOf(t, files, command); strings.Contains(body, "setting: config.memo_limit") != reads {
			t.Errorf("the command %s must read the setting: %v\n%s", command, reads, body)
		}
	}
}

func TestAToolWithAKindOfGitIsGeneratedAgainWithItsOwnFilesAndAlsoAfterTheKindIsGone(t *testing.T) {
	const (
		addresses = "src/util/zz_generated_addresses.rs"
		setting   = "  gitPath:\n    type: string\n    format: program\n    default: git\n    description: Path of git\n"
		port      = "      - kind: gitFetch\n        spec:\n          directory: memoDir\n          program: gitPath\n          signersDirectory: memoDir\n"
	)

	root := copyOfTheTool(t,
		[3]string{"controllers.yaml", "types:\n", setting + "types:\n"},
		[3]string{"controllers.yaml", "          directory: memoDir\n      - MemoStore\n", "          directory: memoDir\n" + port + "      - MemoStore\n"},
	)
	generate := func() map[string]string {
		files, err := programtest.GenerateRoot(t, root)
		if err != nil {
			t.Fatal(err)
		}

		for path, content := range files {
			programtest.Write(t, root, path, content)
		}

		return files
	}

	first := generate()
	if first[addresses] == "" {
		t.Fatalf("the program misses %s", addresses)
	}

	if second := generate(); !maps.Equal(first, second) {
		t.Error("the second generation wrote other files than the first one")
	}

	programtest.Change(t, root, "controllers.yaml", setting, "")
	programtest.Change(t, root, "controllers.yaml", port, "")

	if last := generate(); last[addresses] != "" || last["src/util/mod.rs"] != "" {
		t.Error("the program without a kind of git still holds the layer util")
	}
}

func TestEveryCommandOfAProgramWithASecretHidesAWrongNameOfAnAdapterAndTellsItsOwnSecretToTheScreen(t *testing.T) {
	const (
		hidden = `"unknown value of --memos-storage, expected memory, sqlite. The value is not shown because it may contain a secret"`
		shown  = `"unknown value of --memos-storage {other:?}, expected memory, sqlite"`
	)

	secret := [][3]string{
		{commands, "    default: today\n", "    x-secret: true\n"},
		{"controllers.yaml", "  Title:\n    title: string\n", "  Title:\n    title:\n      type: string\n      x-secret: true\n"},
		{"controllers.yaml", "    title: string\n", "    title:\n      type: string\n      x-secret: true\n"},
	}

	open := [][3]string{
		{commands, "    x-secret: true\n", ""},
		{"controllers.yaml", "    apiToken:\n      type: string\n      x-secret: true\n", "    apiToken: string\n"},
	}

	for name, test := range map[string]struct {
		changes [][3]string
		command string
		wants   []string
	}{
		"a program without a secret":           {open, "show", []string{shown, "Screen::new(None)"}},
		"a command beside a secret of another": {nil, "show", []string{hidden, "Screen::new(None)"}},
		"the server beside a secret":           {nil, "serve", []string{hidden}},
		"a command with a secret":              {secret, "show", []string{hidden, "HiddenSecrets::new(vec![config.title.clone()]);", "Screen::new(Some(secrets.texts()))"}},
	} {
		t.Run(name, func(t *testing.T) {
			files, err := toolWith(t, test.changes...)
			if err != nil {
				t.Fatal(err)
			}

			body := functionOf(t, files, test.command)

			for _, want := range test.wants {
				if !strings.Contains(body, want) {
					t.Errorf("the command misses %s\n%s", want, body)
				}
			}
		})
	}

	files, err := toolWith(t, secret...)
	if err != nil {
		t.Fatal(err)
	}

	if want := "HiddenSecrets::new(vec![config.api_token.clone(), config.title.clone()]);"; !strings.Contains(functionOf(t, files, "write"), want) {
		t.Errorf("the screen of a command with two secrets misses one of them\n%s", functionOf(t, files, "write"))
	}
}

func TestAToolWithoutAServerAndWithoutAPortOfAStoreNeedsNoAsyncRuntime(t *testing.T) {
	root := programtest.Copy(t, "../clirust/testdata/greeter")

	for path, content := range programtest.Build(t, root) {
		if strings.HasSuffix(path, ".rs") && (strings.Contains(content, "tokio") || strings.Contains(content, "serve")) {
			t.Errorf("%s names a server\n%s", path, content)
		}
	}
}

func TestAToolThatDoesNotFitItsProgramIsRefusedByName(t *testing.T) {
	for name, test := range map[string]struct {
		changes [][3]string
		want    string
	}{
		"two names for one program": {
			[][3]string{{"src/driver/cli/forge-dev.yaml", "name: memo\n", "name: memos\n"}},
			`wiring the commands: the cell "cli" names the program "memos" and the wiring names the binary "memo", give both one name`,
		},
		"a method that no command and no server calls": {
			[][3]string{{commands, "  show:\n    description: \"Print a memo of the directory\\r\\nor of the server\"\n    arguments:\n      - title\n    calls: Show.find\n    print: \"{text}\"\n", ""}},
			"no driver calls Show.find, remove the method from controllers.yaml or call it in a driver",
		},
		"a setting that nobody uses": {
			[][3]string{{"controllers.yaml", "settings:\n", "settings:\n  cacheDir:\n    type: string\n    format: directory\n    default: /a\n    description: a\n"}},
			`setting "cacheDir": no port and no default of another setting uses it`,
		},
		"a parameter with the key of a domain": {
			[][3]string{
				{commands, "  mood:\n", "  memosStorage:\n    type: string\n    default: a\n    description: a\n  mood:\n"},
				{commands, "    arguments:\n      - title\n", "    arguments:\n      - title\n      - memosStorage\n"},
				{"controllers.yaml", "  Title:\n", "  Title:\n    memosStorage: string\n"},
			},
			`the environment variable MEMO_MEMOS_STORAGE already belongs to key "memosStorage"`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := toolWith(t, test.changes...)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}
