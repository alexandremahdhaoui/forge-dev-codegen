// Copyright 2024 Alexandre Mahdhaoui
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

package vectorsrust_test

import (
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargotest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/caserun"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const repository = "../.."

func TestTheStageOfThisRepositoryIsTheDocumentedOne(t *testing.T) {
	content, err := os.ReadFile(filepath.Join(repository, "forge.yaml"))
	if err != nil {
		t.Fatalf("reading forge.yaml: %v", err)
	}

	var forge struct {
		Test []struct {
			Name string `json:"name"`
			Spec struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"spec"`
		} `json:"test"`
	}
	if err := yaml.Unmarshal(content, &forge); err != nil {
		t.Fatalf("reading forge.yaml: %v", err)
	}

	want := vectorcase.StageArguments("demo/memo/Cargo.toml", "demo/memo/target")

	for _, stage := range forge.Test {
		if stage.Name != "demo-memo-e2e" {
			continue
		}

		if stage.Spec.Command != vectorcase.StageCommand || !slices.Equal(stage.Spec.Args, want) {
			t.Fatalf("the stage starts %s %q\nwant %s %q", stage.Spec.Command, stage.Spec.Args, vectorcase.StageCommand, want)
		}

		return
	}

	t.Fatal("forge.yaml has no stage demo-memo-e2e")
}

func TestTheUsageTextHoldsTheStageThatTheLinterAccepts(t *testing.T) {
	text, err := os.ReadFile(filepath.Join(repository, "cmd", "vectors-rust", "docs", "usage.md"))
	if err != nil {
		t.Fatalf("reading the usage text: %v", err)
	}

	if want := vectorcase.StageArguments("", "target")[1]; !strings.Contains(strings.Join(strings.Fields(string(text)), " "), want) {
		t.Fatalf("the usage text does not hold %q", want)
	}
}

func sandboxOf(target string, open ...string) []string {
	_, words, _ := strings.Cut(vectorcase.StageArguments("", target)[1], "exec ")
	sandbox := strings.Fields(words)

	return slices.Insert(sandbox, slices.Index(sandbox, "--remount-ro"), open...)
}

func insteadOfTheCases(target string, words ...string) []string {
	sandbox := sandboxOf(target)

	return append(sandbox[:len(sandbox)-1], words...)
}

func start(t *testing.T, words []string) (string, int) {
	t.Helper()

	return startIn(t, "", words)
}

func startIn(t *testing.T, directory string, words []string) (string, int) {
	t.Helper()

	cmd := exec.Command(words[0], words[1:]...)
	cmd.Dir = directory

	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		t.Fatalf("starting %s: %v", words[0], err)
	}

	t.Logf("%s\n[exit code %d]", out, cmd.ProcessState.ExitCode())

	return string(out), cmd.ProcessState.ExitCode()
}

func TestTheStageKeepsTheHomeTheNetworkAndWindowsOutOfReach(t *testing.T) {
	t.Run("the real home directory", func(t *testing.T) {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatalf("finding the home directory: %v", err)
		}

		words := []string{"/bin/sh", "-c", `ls -A "$1" 2>/dev/null | grep -c .`, "sh", home}

		if out, code := start(t, words); code != 0 {
			t.Fatalf("outside of the sandbox the home directory holds %s entries, so this test proves nothing", out)
		}

		if out, code := start(t, insteadOfTheCases(targetWith(t, nil), words...)); code != 1 || out != "0\n" {
			t.Fatalf("inside of the sandbox the home directory holds %s entries", out)
		}
	})

	t.Run("the network", func(t *testing.T) {
		server, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("starting a server: %v", err)
		}

		t.Cleanup(func() { _ = server.Close() })

		_, port, _ := net.SplitHostPort(server.Addr().String())
		words := []string{"/bin/bash", "-c", "exec 3<>/dev/tcp/127.0.0.1/" + port}

		if out, code := start(t, words); code != 0 {
			t.Fatalf("outside of the sandbox the server is out of reach, so this test proves nothing\n%s", out)
		}

		if out, code := start(t, insteadOfTheCases(targetWith(t, nil), words...)); code == 0 {
			t.Fatalf("inside of the sandbox the server answers\n%s", out)
		}
	})

	t.Run("a Windows program", func(t *testing.T) {
		content, err := os.ReadFile("/mnt/c/Windows/System32/cmd.exe")
		if err != nil {
			t.Skip("this machine has no Windows program")
		}

		target := targetWith(t, content)
		windowsProgram := []string{filepath.Join(target, "debug", "cmd.exe"), "/c", "exit 7"}

		out, code := start(t, windowsProgram)
		for tries := 1; tries < 6 && strings.Contains(out, "accept4 failed 110"); tries++ {
			out, code = start(t, windowsProgram)
		}

		if code != 7 {
			t.Fatalf("outside of the sandbox the Windows program does not run, so this test proves nothing\n%s", out)
		}

		if out, code := start(t, insteadOfTheCases(target, "/bin/sh", "-c", "/tmp/target/cmd.exe /c 'exit 7'")); code == 0 || code == 7 || strings.Contains(out, "accept4 failed") {
			t.Fatalf("the sandbox did not block the Windows program\n%s", out)
		}

		if out, code := start(t, insteadOfTheCases(target, "/bin/sh", "-c", "ls /mnt/c")); code == 0 {
			t.Fatalf("inside of the sandbox the Windows drive is in reach\n%s", out)
		}
	})
}

func targetWith(t *testing.T, windowsProgram []byte) string {
	t.Helper()

	target := t.TempDir()
	if err := os.Mkdir(filepath.Join(target, "debug"), 0o755); err != nil {
		t.Fatalf("creating the build directory: %v", err)
	}

	if err := os.WriteFile(filepath.Join(target, "debug", "cmd.exe"), windowsProgram, 0o755); err != nil {
		t.Fatalf("copying a Windows program: %v", err)
	}

	return target
}

type demo struct {
	crate  string
	target string
}

func copyOfTheDemo(t *testing.T, name string) demo {
	t.Helper()

	if _, err := exec.LookPath("cargo"); err != nil {
		t.Skip("cargo is not on PATH")
	}

	from := filepath.Join(repository, "demo", name)
	root := t.TempDir()
	d := demo{crate: filepath.Join(root, name), target: filepath.Join(root, "target")}

	err := filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		relative, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}

		if entry.IsDir() {
			if relative == "target" {
				return filepath.SkipDir
			}

			return os.MkdirAll(filepath.Join(d.crate, relative), 0o755)
		}

		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		return os.WriteFile(filepath.Join(d.crate, relative), content, 0o644)
	})
	if err != nil {
		t.Fatalf("copying the demo tool: %v", err)
	}

	return d
}

func (d demo) stage(t *testing.T) (string, int) {
	t.Helper()

	cargotest.ShareLibraries(t, d.crate, "build")

	return startIn(t, d.crate, append([]string{vectorcase.StageCommand}, vectorcase.StageArguments(filepath.Join(d.crate, "Cargo.toml"), d.target)...))
}

func (d demo) playedByTheRunner(t *testing.T, tool, limit string) string {
	t.Helper()

	stage, err := caserun.Read(caserun.Options{
		RootDir: d.crate, Cases: vectorcase.Path, Binary: filepath.Join(d.target, "debug", tool), StepLimit: limit,
		Defaults: vectorcase.Defaults{Mode: vectorcase.ModeOfANewFile},
	})
	if err != nil {
		t.Fatalf("reading the stage: %v", err)
	}

	results, err := stage.Play(t.Context(), nil)
	if err != nil {
		t.Fatalf("playing the cases: %v", err)
	}

	var out strings.Builder

	for _, result := range results {
		if len(result.Reasons) == 0 {
			out.WriteString("ok      " + result.Case + "\n")
		} else {
			out.WriteString("FAILED  " + result.Case + "\n" + strings.Join(result.Reasons, "\n") + "\n")
		}
	}

	t.Logf("the runner:\n%s", out.String())

	return out.String()
}

func resultsIn(out string) []string {
	return slices.DeleteFunc(strings.Split(out, "\n"), func(line string) bool {
		return !strings.HasPrefix(line, "ok      ") && !strings.HasPrefix(line, "FAILED  ")
	})
}

func (d demo) replace(t *testing.T, file, before, after string) {
	t.Helper()

	path := filepath.Join(d.crate, file)

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", file, err)
	}

	if !strings.Contains(string(content), before) {
		t.Fatalf("%s holds no %q, so this test plants nothing", file, before)
	}

	if err := os.WriteFile(path, []byte(strings.Replace(string(content), before, after, 1)), 0o644); err != nil {
		t.Fatalf("writing %s: %v", file, err)
	}
}

func TestTheCasesOfMemoPassOnlyInsideTheSandboxAndOnlyWithoutAFault(t *testing.T) {
	t.Parallel()

	d := copyOfTheDemo(t, "memo")
	built := make(chan struct{})

	t.Run("every case passes inside of the sandbox", func(t *testing.T) {
		t.Parallel()

		defer close(built)

		if out, code := d.stage(t); code != 0 || !strings.HasSuffix(out, " cases, 0 failed\n") {
			t.Fatalf("the stage gives the exit code %d\n%s", code, out)
		}
	})

	t.Run("no case runs without bubblewrap", func(t *testing.T) {
		t.Parallel()

		<-built

		out, code := start(t, []string{filepath.Join(d.target, "debug", "examples", "cases")})
		if code != 2 || !strings.HasPrefix(out, "no case ran: ") || !strings.HasSuffix(out, "start the cases inside bubblewrap\n") {
			t.Fatalf("the program gives the exit code %d\n%s", code, out)
		}
	})

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("finding the home directory: %v", err)
	}

	for name, test := range map[string]struct {
		open []string
		want string
	}{
		"the home directory":   {[]string{"--ro-bind", home, home}, "is in reach"},
		"the network":          {[]string{"--share-net"}, "the network device"},
		"the Windows drive":    {[]string{"--dir", "/mnt/c"}, "/mnt is in reach and leads to Windows programs"},
		"the Windows socket":   {[]string{"--dir", "/run/WSL/1_interop"}, "/run/WSL is in reach and leads to Windows programs"},
		"a writable directory": {[]string{"--tmpfs", "/var/tmp"}, "a run can write to /var/tmp, and no case would see the change"},
	} {
		t.Run("no case runs with an open door to "+name, func(t *testing.T) {
			t.Parallel()

			<-built

			out, code := start(t, sandboxOf(d.target, test.open...))
			if code != 2 || !strings.HasPrefix(out, "no case ran: ") || !strings.Contains(out, test.want) {
				t.Fatalf("the stage gives the exit code %d, want 2 and %q\n%s", code, test.want, out)
			}
		})
	}

	const (
		write     = "src/controller/write_controller.rs"
		show      = "src/controller/show_controller.rs"
		runner    = "e2e/zz_generated_cases.rs"
		files     = "src/adapter/zz_generated_run_files.rs"
		startOf   = "        let path = "
		inTheShow = "    fn find(&self, ports: &ShowReadOnlyPorts, input: Title) -> Result<Memo, ControllerError> {\n"
	)

	first := func(code string) string { return code + "\n" + startOf }
	openMode := func(file, mode string) string {
		return `        if let Ok(state) = std::env::var("MEMO_STATE_DIR") {
            use std::os::unix::fs::PermissionsExt;
            std::fs::set_permissions(format!("{state}` + file + `"), std::fs::Permissions::from_mode(` + mode + `)).ok();
        }`
	}

	for _, test := range []struct{ name, file, before, after, want string }{
		{"a wrong text", write, "input.text.to_uppercase()", "input.text.to_lowercase()", "FAILED  preview_shows_a_loud_memo_and_changes_nothing\n  stdout is "},
		{"a wrong file", write, "list.push(b'\\n');", "list.extend(b\" \\n\");", "  memoDir/list.txt is \"today \\n\"\n  the case expects \"today\\n\""},
		{"a file that nobody expects", show, startOf, first(`std::fs::write("left-over", "").ok();`), "  left-over appeared, and expect.files does not list it"},
		{"a missing refusal", write, "input.text.is_empty()", "input.text == \"-\"", "FAILED  write_refuses_a_memo_without_a_text\n  stdout is "},
		{"another separator between the tags", write, `input.tags.join(" ")`, `input.tags.join("; rm ")`, "FAILED  write_creates_the_memo_and_the_list\n  stdout is "},
		{"a title that nobody reads", write, `format!("{}.txt", input.title)`, `"today.txt".to_string()`, "FAILED  write_adds_another_title_to_the_list\n  stdout is "},
		{"a list that loses its entries", write, "list.extend(title", "list.clear();\n        list.extend(title", "FAILED  write_adds_another_title_to_the_list\n  stdout is "},
		{"an open mode of the memo", write, "mode: MODE,", "mode: 0o666,", "FAILED  write_creates_the_memo_and_the_list\n  the mode of memoDir/today.txt is 666, the case expects 600"},
		{"a mode of the list that stays", write, "mode: MODE,\n            content: list_with", "mode: list.as_ref().map_or(MODE, |file| file.mode),\n            content: list_with", "FAILED  write_changes_only_the_mode_of_the_files\n  stdout is "},
		{"an open mode of the directory", write, startOf, first(`        if let Ok(memos) = std::env::var("MEMO_MEMO_DIR") {
            use std::os::unix::fs::PermissionsExt;
            std::fs::set_permissions(memos, std::fs::Permissions::from_mode(0o777)).unwrap();
        }`), "  the mode of memoDir changed from 755 to 777"},
		{"a copy of the token in the state directory", write, startOf, first(`        if let Ok(state) = std::env::var("MEMO_STATE_DIR") {
            std::fs::create_dir_all(&state).ok();
            std::fs::write(format!("{state}/copy.txt"), &input.api_token).ok();
        }`), "  stateDir/copy.txt appeared, and the generated code never writes this file"},
		{"a wrong list of written files", show, startOf, first(`        if let (Ok(state), Ok(memos)) = (std::env::var("MEMO_STATE_DIR"), std::env::var("MEMO_MEMO_DIR")) {
            let place = format!("{{\"root\":\"{memos}\",\"name\":\"friday.txt\"}}");
            let list = format!("{{\"version\":1,\"files\":[{{\"place\":{place},\"checksum\":\"0600 0\",\"owner\":\"\"}}]}}");
            std::fs::create_dir_all(&state).ok();
            std::fs::write(format!("{state}/written.json"), list).ok();
        }`), "FAILED  show_reads_the_title_from_the_config_file\n  stateDir/written.json does not agree with {memoDir}/friday.txt on the disk"},
		{"a text after the list of written files", show, startOf, first(`        if let Ok(state) = std::env::var("MEMO_STATE_DIR") {
            std::fs::create_dir_all(&state).ok();
            std::fs::write(format!("{state}/written.json"), "{\"version\":1,\"files\":[]} more").ok();
        }`), "FAILED  show_reads_the_title_from_the_config_file\n  reading stateDir/written.json: "},
		{"a missing file without a checksum", show, startOf, first(`        if let (Ok(state), Ok(memos)) = (std::env::var("MEMO_STATE_DIR"), std::env::var("MEMO_MEMO_DIR")) {
            let place = format!("{{\"root\":\"{memos}\",\"name\":\"gone.txt\"}}");
            let list = format!("{{\"version\":1,\"files\":[{{\"place\":{place},\"checksum\":\"\",\"owner\":\"\"}}]}}");
            std::fs::create_dir_all(&state).ok();
            std::fs::write(format!("{state}/written.json"), list).ok();
        }`), "  stateDir/written.json does not agree with {memoDir}/gone.txt on the disk"},
		{"a copy of the token in the home directory", write, startOf, first(`        std::fs::write("/home/leak.txt", &input.api_token).unwrap();`), "FAILED  write_creates_the_memo_and_the_list\n  the exit code is 101"},
		{"a copy of the token in the temporary directory", write, startOf, first(`        std::fs::write("/tmp/leak.txt", &input.api_token).unwrap();`), "FAILED  write_creates_the_memo_and_the_list\n  /tmp/leak.txt appeared outside of the directory of the case"},
		{"a copy of the token beside the case", write, startOf, first(`        std::fs::write("../leak.txt", &input.api_token).unwrap();`), "FAILED  write_creates_the_memo_and_the_list\n  /tmp/cases/leak.txt appeared outside of the directory of the case"},
		{"a process that stays", show, inTheShow, inTheShow + `        std::process::Command::new("sleep")
            .arg("1000")
            .stdin(std::process::Stdio::null())
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null())
            .spawn()
            .unwrap();
`, "FAILED  show_reads_the_title_from_the_config_file\n  the run left a process behind: sleep 1000"},
		{"an open mode of the state directory", write, startOf, first(openMode("", "0o777")), "FAILED  write_creates_the_memo_and_the_list\n  the mode of stateDir is 777, the case expects 700"},
		{"an open mode of the lock", write, startOf, first(openMode("/lock", "0o666")), "FAILED  write_creates_the_memo_and_the_list\n  the mode of stateDir/lock is 666, the case expects 600"},
		{"an open mode of the list of written files", write, startOf, first(`        if let Ok(state) = std::env::var("MEMO_STATE_DIR") {
            std::fs::write(format!("{state}/written.json"), "{\"version\":1,\"files\":[]}").ok();
        }`), "FAILED  write_creates_the_memo_and_the_list\n  the mode of stateDir/written.json is 644, the case expects 600"},
		{"a yes that nobody typed", "src/driver/cli/zz_generated_screen.rs", `"y" | "yes" => Ok(()),`, "\"n\" => Err(DriverError(\"Canceled, this change was not made\".to_string())),\n            answer if !answer.is_empty() => Ok(()),", "FAILED  an_answer_that_is_no_yes_keeps_the_first_memo\n  the exit code is 0"},
		{"tags in upper case", write, `input.tags.join(" ")`, `if matches!(input.mood, Mood::Loud) { input.tags.join(" ").to_uppercase() } else { input.tags.join(" ") }`, "FAILED  preview_shows_a_loud_memo_and_changes_nothing\n  stdout is "},
		{"a text without its spaces", write, "input.text.clone()", "input.text.trim().to_string()", "FAILED  write_keeps_the_spaces_of_the_text\n  stdout is "},
		{"an error of the server that nobody sees", show, ".get(&input.title)?", ".get(&input.title)\n            .ok()\n            .flatten()", "FAILED  show_reports_an_error_of_the_server\n  stderr is "},
		{"the server before the directory", show, inTheShow, inTheShow + "        if let Ok(Some(memo)) = ports.memo_store.get(&input.title) {\n            return Ok(memo);\n        }\n", "FAILED  show_reads_the_directory_before_the_server\n  stdout is \"from the server\\n\""},
		{"a variable that nobody declared", show, `format!("{}.txt", input.title)`, `format!("{}{}.txt", std::env::var("USER").unwrap_or_default(), input.title)`, "FAILED  show_reads_the_title_from_the_config_file\n  the exit code is 1"},
		{"a directory that nobody creates", files, "        Err(Errno::NOENT) => return Ok(None),\n        Err(error) => {", "        Err(error) => {", "FAILED  write_creates_the_memo_and_the_list\n  the exit code is 1"},
		{"another field of the memo of the server", show, ".get(&input.title)?", ".get(&input.title)?\n            .map(|memo| Memo { text: memo.id.clone(), ..memo })", "FAILED  show_reads_a_memo_of_the_server\n  stdout is \"today\\n\""},
		{"a write in a command with readOnly: true", show, inTheShow, inTheShow + "        ports.memo_store.put(Memo { id: input.title.clone(), text: String::new() })?;\n", "error[E0599]: no method named `put` found for struct `MemoStoreReadOnly<'a>`"},
		{"a write around the port that only reads", show, inTheShow, inTheShow + "        ports.memo_store.0.put(Memo { id: input.title.clone(), text: String::new() })?;\n", "error[E0616]: field `0` of struct `MemoStoreReadOnly` is private"},
		{"a refusal that nobody declared", write, startOf, first(`        if input.title.len() > 20 {
            return Err(ControllerError::Refused("the title is too long".to_string()));
        }`), "error[E0599]: no associated function or constant named `Refused` found for struct `ControllerError`"},
	} {
		t.Run("the stage fails after "+test.name, func(t *testing.T) {
			t.Parallel()

			d := copyOfTheDemo(t, "memo")
			d.replace(t, test.file, test.before, test.after)

			out, code := d.stage(t)
			if code == 0 || !strings.Contains(out, test.want) {
				t.Fatalf("the stage gives the exit code %d, want a failure and %q\n%s", code, test.want, out)
			}

			if len(resultsIn(out)) == 0 {
				return
			}

			played := d.playedByTheRunner(t, "memo", "60s")
			if !strings.Contains(played, test.want) || !slices.Equal(resultsIn(played), resultsIn(out)) {
				t.Fatalf("the runner and the generated program disagree, want %q\n%s\n%s", test.want, played, out)
			}
		})
	}

	t.Run("a run that never ends fails the case", func(t *testing.T) {
		t.Parallel()

		const limit = "Duration::from_secs(60)"

		d := copyOfTheDemo(t, "memo")
		d.replace(t, runner, limit, "Duration::from_secs(1)")
		d.replace(t, show, inTheShow, inTheShow+"        while !input.title.is_empty() {\n            std::thread::yield_now();\n        }\n")

		if out, code := d.stage(t); code != 1 || !strings.Contains(out, "FAILED  show_reads_the_title_from_the_config_file\n  the run did not end within 1s") {
			t.Fatalf("the stage gives the exit code %d\n%s", code, out)
		}

		if played := d.playedByTheRunner(t, "memo", "1s"); !strings.Contains(played, "FAILED  show_reads_the_title_from_the_config_file\n  the run did not end within 1s\n") {
			t.Fatalf("the runner gives\n%s", played)
		}
	})
}
