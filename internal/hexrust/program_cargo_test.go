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
	"bufio"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clippylist"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/testenvsqlite"
)

const (
	program = "testdata/social"

	serverStopTimeout = time.Minute
)

var cellsOfTheProgram = []string{"driver/lines", "driver/tray", "adapter/identity_client"}

func builtBinary(root, name string) string {
	return filepath.Join(root, "target", "debug", name)
}

func writeUnder(t *testing.T, root string) func(rel, content string) {
	t.Helper()

	return func(rel, content string) {
		t.Helper()

		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("making %s: %v", filepath.Dir(p), err)
		}

		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("writing %s: %v", p, err)
		}
	}
}

func copyOfTheProgram(t *testing.T) string {
	t.Helper()

	return copyOf(t, program)
}

func copyOf(t *testing.T, fixture string) string {
	t.Helper()

	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(clippylist.File, filepath.Join(root, clippylist.Link)); err != nil {
		t.Fatal(err)
	}

	return root
}

func change(t *testing.T, root, file, old, replacement string) {
	t.Helper()

	path := filepath.Join(root, file)

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(content), old) {
		t.Fatalf("%s holds no %q", file, old)
	}

	writeUnder(t, root)(file, strings.Replace(string(content), old, replacement, 1))
}

func serviceOf(wiring []byte) string {
	_, rest, named := strings.Cut(string(wiring), "binary: ")
	if !named {
		return "nameless"
	}

	binary, _, _ := strings.Cut(rest, "\n")

	return binary
}

func generate(t *testing.T, root string, cells ...string) (map[string]string, error) {
	t.Helper()

	wiring, err := os.ReadFile(filepath.Join(root, "wiring.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	files, err := hexrust.Generate(hexrust.Options{Service: serviceOf(wiring), SrcDir: root, Cells: cells, Wiring: wiring})
	byPath := map[string]string{}

	for _, f := range files {
		byPath[f.Path] = f.Content
	}

	return byPath, err
}

func generateInto(t *testing.T, root string, cells ...string) map[string]string {
	t.Helper()

	files, err := generate(t, root, cells...)
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	wiring, err := os.ReadFile(filepath.Join(root, "wiring.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	keys, err := configgen.FromOpenAPI([]byte(files[hexrust.ConfigSpecFile]), serviceOf(wiring))
	if err != nil {
		t.Fatalf("reading the config spec: %v", err)
	}

	loader, err := configgen.Emit(configgen.LangRust, "config", keys)
	if err != nil {
		t.Fatalf("generating the config loader: %v", err)
	}

	write := writeUnder(t, root)
	for path, content := range files {
		write(path, content)
	}

	write(filepath.Join("src/config", loader.Path), loader.Content)

	return files
}

func cargo(t *testing.T, root string, arguments ...string) (string, error) {
	t.Helper()

	return programtest.Cargo(t, root, filepath.Join(root, "target"), arguments...)
}

func TestTheProgramKeepsItsLayersAndPassesItsTestsAndClippy(t *testing.T) {
	t.Parallel()

	root := copyOfTheProgram(t)
	generateInto(t, root, cellsOfTheProgram...)

	for _, arguments := range [][]string{
		{"test"},
		{"clippy", "--all-targets", "--", "-D", "warnings"},
	} {
		if out, err := cargo(t, root, arguments...); err != nil {
			t.Fatalf("cargo %s: %v\n%s", strings.Join(arguments, " "), err, out)
		}
	}

	programtest.CheckLayers(t, root)
}

type server struct {
	command *exec.Cmd
	port    string
	stderr  strings.Builder
}

func environmentOf(home string) []string {
	return []string{"HOME=" + home, "SOCIAL_HEALTH_ADDR=127.0.0.1:0", "SOCIAL_FRIENDS_STORAGE_SQLITE_PATH=" + filepath.Join(home, "friends.db")}
}

func start(t *testing.T, binary, home string, arguments ...string) *server {
	t.Helper()

	command := exec.Command(binary, arguments...)
	command.Env = environmentOf(home)

	return run(t, command)
}

func run(t *testing.T, command *exec.Cmd) *server {
	t.Helper()

	s := &server{command: command}
	s.command.Stderr = &s.stderr

	stdout, err := s.command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := s.command.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = s.command.Process.Kill()
		_ = s.command.Wait()
	})

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("the program announced nothing: %v\n%s", err, s.stderr.String())
	}

	s.port = strings.TrimSpace(strings.TrimPrefix(line, "LISTENING "))

	return s
}

func (s *server) ask(t *testing.T, line string) string {
	t.Helper()

	connection, err := net.Dial("tcp", "127.0.0.1:"+s.port)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = connection.Close() }()

	if _, err := fmt.Fprintln(connection, line); err != nil {
		t.Fatal(err)
	}

	answer, err := bufio.NewReader(connection).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}

	return strings.TrimSpace(answer)
}

func TestTheProgramAnswersThroughItsLoginItsStoresAndItsFiles(t *testing.T) {
	t.Parallel()

	root := copyOfTheProgram(t)
	generateInto(t, root, cellsOfTheProgram...)

	if out, err := cargo(t, root, "build"); err != nil {
		t.Fatalf("cargo build: %v\n%s", err, out)
	}

	const bob = "0c6d2f4e-1f43-4a57-9a43-5d4f0a1b2c3d"

	home := t.TempDir()
	writeUnder(t, home)("notes/today", "rain\nand wind\n")

	binary := builtBinary(root, "social")
	running := start(t, binary, home, "--identity-client-endpoint=here", "--friends-storage-sqlite-path="+filepath.Join(home, "chats"))

	for _, exchange := range []struct{ asked, answered string }{
		{"list", "0 chats"},
		{"watch a", "watching"},
		{"read today", "rain"},
		{"read tomorrow", `noteIsUnknown: no note has the title "tomorrow"`},
		{"accept wrong a", "unauthorized: verifying the ticket: refused: the ticket is not valid"},
		{"accept while-the-server-is-gone a", `internalServerError: calling "VerifyTicket on here": no answer within 5s: the connection is closed`},
		{"accept while-the-server-answers-serviceUnavailable a", `serviceUnavailable: the login server is not available, try again: the login server is not available, try again: calling "VerifyTicket on here": refused with serviceUnavailable: a text of the identity server`},
		{"accept while-the-server-answers-notFound a", `internalServerError: calling "VerifyTicket on here": refused with notFound: a text of the identity server`},
		{"accept while-the-server-answers-badGateway a", `internalServerError: calling "VerifyTicket on here": refused with badGateway: a text of the identity server`},
		{"accept while-the-server-answers-unauthorized a", "unauthorized: verifying the ticket: refused: a text of the identity server"},
		{"accept while-the-server-answers-requestNotValid a", "unauthorized: verifying the ticket: refused: a text of the identity server"},
		{"accept ticket-of-bob a", "internalServerError: the field account_id in the answer of VerifyTicket of IdentityClient holds no UUID, and an event names a user only by UUID"},
		{"accept ticket-of-" + bob + " " + bob, "requestIsYours: a person cannot accept a request of the same person"},
		{"accept ticket-of-" + bob + " a", `chatIsUnknown: no chat has the reference "a"`},
		{"drop", `internalServerError: the pass store holds no row under id "old"`},
	} {
		if got := running.ask(t, exchange.asked); got != exchange.answered {
			t.Errorf("%q answers %q, want %q", exchange.asked, got, exchange.answered)
		}
	}

	changed := start(t, binary, home, "--identity-client-endpoint=here", "--note-limit=3", "--note-is-loud=true",
		"--note-pause=1500ms", "--note-style=very-timed", "--note-end=!", "--identity-client-default-operation-time-limit=700ms")

	if got := changed.ask(t, "accept while-the-server-is-gone a"); !strings.Contains(got, "no answer within 700ms") {
		t.Errorf("a client with another time limit answers %q", got)
	}

	if got, want := changed.ask(t, "read today"), "RAI after 1500 milliseconds!"; got != want {
		t.Errorf("a controller that reads other settings answers %q, want %q", got, want)
	}

	guarded := func(secret string, arguments ...string) *exec.Cmd {
		command := exec.Command(binary, append(arguments, "--identity-client-endpoint=here", "--ticket-verifier=ticket_verifier_secret", "--ticket-verifier-secret-id="+bob)...)
		command.Env = append(environmentOf(home), "SOCIAL_TICKET_VERIFIER_SECRET_SECRET="+secret)

		return command
	}

	taken := "127.0.0.1:" + running.port
	if said, err := guarded(taken, "--lines-addr="+taken).CombinedOutput(); err == nil || !strings.Contains(string(said), "serving lines on hidden: Address already in use") || strings.Contains(string(said), taken) {
		t.Errorf("a main whose error holds a secret ends with %v and prints %q", err, said)
	}

	if got, want := run(t, guarded("tomorrow")).ask(t, "read tomorrow"), `noteIsUnknown: no note has the title "hidden"`; got != want {
		t.Errorf("a controller whose error holds a secret answers %q, want %q", got, want)
	}

	for _, refused := range []struct{ argument, want string }{
		{"--note-limit=many", "note-limit"},
		{"--identity-client-default-operation-time-limit=0s", "reading the parameter identity_client_default_operation_time_limit: the time is not above 0"},
		{"--identity-client-default-operation-time-limit=-5s", "reading the parameter identity_client_default_operation_time_limit: the time is not above 0"},
		{"--friends-storage=postgres", "social: unknown value of --friends-storage, expected memory, sqlite. The value is not shown because it may contain a secret"},
		{"--ticket-verifier=ticket_verifier_secret", "resolving ticket_verifier_secret_id when ticket_verifier is ticket_verifier_secret"},
		{"--driver-lines=false", "every driver is disabled, enable at least one of lines, spare"},
		{"--clock=typed\xff", "social: the argument 2 is not valid UTF-8\n"},
		{"--lines-addr=127.0.0.1:" + running.port, "social: binding the lines driver, which reads --lines-addr, SOCIAL_LINES_ADDR or the config file: serving lines on 127.0.0.1:" + running.port + ": Address already in use"},
	} {
		command := exec.Command(binary, "--identity-client-endpoint=here", refused.argument)
		command.Env = environmentOf(home)

		out, err := command.CombinedOutput()
		if err == nil || !strings.Contains(string(out), refused.want) {
			t.Errorf("%s ends with %v and prints %q, want %q", refused.argument, err, out, refused.want)
		}
	}
}

func TestAllStoresOfADomainLiveInTheOneFileThatTheUserNames(t *testing.T) {
	t.Parallel()

	root := copyOfTheProgram(t)
	generateInto(t, root, cellsOfTheProgram...)

	if out, err := cargo(t, root, "build"); err != nil {
		t.Fatalf("cargo build: %v\n%s", err, out)
	}

	binary, home := builtBinary(root, "social"), t.TempDir()
	expect := func(what, want string, arguments ...string) {
		t.Helper()

		running := start(t, binary, home, append(arguments, "--identity-client-endpoint=here")...)
		if code, stderr := running.end(t, "end"); code != 0 || stderr != want {
			t.Errorf("%s ends with %d and prints %q, want %q", what, code, stderr, want)
		}
	}

	nameless := exec.Command(binary, "--identity-client-endpoint=here")
	nameless.Env = []string{"HOME=" + home, "SOCIAL_HEALTH_ADDR=127.0.0.1:0"}

	const missing = "social: loading the configuration: resolving friends_storage_sqlite_path when friends_storage is sqlite: set it with --friends-storage-sqlite-path, SOCIAL_FRIENDS_STORAGE_SQLITE_PATH or the config file\n"
	if out, err := nameless.CombinedOutput(); err == nil || string(out) != missing {
		t.Errorf("a program without the path of its file ends with %v and prints %q, want %q", err, out, missing)
	}

	expect("a new file", "")

	files, err := filepath.Glob(filepath.Join(home, "*.db"))
	if err != nil || !slices.Equal(files, []string{filepath.Join(home, "friends.db")}) {
		t.Errorf("the program created the files %v and the error is %v", files, err)
	}

	writer, err := testenvsqlite.DetectWriter()
	if err != nil {
		t.Skip(err)
	}

	old := filepath.Join(home, "old.db")
	if err := writer.Write(t.Context(), old, `CREATE TABLE "Chat" ("id" TEXT PRIMARY KEY, body TEXT NOT NULL);`); err != nil {
		t.Fatal(err)
	}

	inTheOldFile := "--friends-storage-sqlite-path=" + old
	refused := exec.Command(binary, "--identity-client-endpoint=here", inTheOldFile)
	refused.Env = environmentOf(home)

	refusal := fmt.Sprintf("social: building the chat_sqlite adapter of social: the sqlite file %q is not empty and lacks these tables of the program: \"pass\". "+
		"Check the path of the file. If the file is the right one, "+
		"start the program once with --friends-storage-sqlite-create-missing-tables, and the program creates the tables without rows\n", old)
	if out, err := refused.CombinedOutput(); err == nil || string(out) != refusal {
		t.Errorf("a file without a table ends with %v and prints %q, want %q", err, out, refusal)
	}

	created := "created the table %q in the sqlite file " + strconv.Quote(old) + ", because the file existed without this table\n"
	expect("a file that may get a table", fmt.Sprintf(created, "pass"), inTheOldFile, "--friends-storage-sqlite-create-missing-tables")
	expect("the same file again", "", inTheOldFile)
	expect("a domain in memory", "", "--friends-storage=memory", "--friends-storage-sqlite-path=")
}

func (s *server) end(t *testing.T, line string) (int, string) {
	t.Helper()

	connection, err := net.Dial("tcp", "127.0.0.1:"+s.port)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = connection.Close() }()

	if _, err := fmt.Fprintln(connection, line); err != nil {
		t.Fatal(err)
	}

	return s.ended()
}

func (s *server) ended() (int, string) {
	timer := time.AfterFunc(serverStopTimeout, func() { _ = s.command.Process.Kill() })
	defer timer.Stop()

	_ = s.command.Wait()

	return s.command.ProcessState.ExitCode(), s.stderr.String()
}

func TestTheProgramEndsWithItsServersAndPrintsTheWholeCause(t *testing.T) {
	root := copyOfTheProgram(t)
	generateInto(t, root, cellsOfTheProgram...)

	if out, err := cargo(t, root, "build"); err != nil {
		t.Fatalf("cargo build: %v\n%s", err, out)
	}

	const broken = "social: serving the lines driver: serving lines on 127.0.0.1:0: the peer sent a break\n"

	for name, c := range map[string]struct {
		line      string
		arguments []string
		code      int
		stderr    string
	}{
		"the only server ends":             {"end", nil, 0, ""},
		"the only server fails":            {"break", nil, 1, broken},
		"another server runs beside it":    {"break", []string{"--driver-spare=true"}, 1, broken},
		"a server that panics is no peace": {"panic", nil, 1, "social: joining a driver: "},
	} {
		t.Run(name, func(t *testing.T) {
			running := start(t, builtBinary(root, "social"), t.TempDir(), append(c.arguments, "--identity-client-endpoint=here")...)

			code, stderr := running.end(t, c.line)
			if code != c.code || !strings.Contains(stderr, c.stderr) || c.stderr == "" && stderr != "" {
				t.Errorf("the program ends with %d and prints %q, want %d and %q", code, stderr, c.code, c.stderr)
			}
		})
	}

	t.Run("a crash of the main part ends the program with 1", func(t *testing.T) {
		command := exec.Command(builtBinary(root, "social"), "--lines-addr=crash", "--identity-client-endpoint=here")
		command.Env = environmentOf(t.TempDir())

		out, _ := command.CombinedOutput()
		if code := command.ProcessState.ExitCode(); code != 1 || !strings.Contains(string(out), "the main part crashes") {
			t.Errorf("the program ends with %d and prints %q", code, out)
		}
	})

	for _, signal := range []os.Signal{syscall.SIGTERM, os.Interrupt} {
		t.Run("the signal "+signal.String()+" is no failure", func(t *testing.T) {
			running := start(t, builtBinary(root, "social"), t.TempDir(), "--driver-spare=true", "--identity-client-endpoint=here")
			if got := running.ask(t, "list"); got != "0 chats" {
				t.Fatalf("the program answers %q", got)
			}

			sent := time.Now()
			if err := running.command.Process.Signal(signal); err != nil {
				t.Fatal(err)
			}

			code, stderr := running.ended()
			if took := time.Since(sent); code != 0 || stderr != "" || took > 4*time.Second {
				t.Errorf("the program ends with %d after %s and prints %q", code, took, stderr)
			}
		})
	}
}

func TestAProgramWithoutAServerNeedsNoAsyncRuntimeAndRefusesAnUnknownArgument(t *testing.T) {
	t.Parallel()

	root := copyOf(t, stores)

	for path, content := range generateInto(t, root, "driver/idle") {
		if path != "src/adapter/zz_generated_google_verifier_jwks.rs" && strings.HasSuffix(path, ".rs") && strings.Contains(content, "tokio") {
			t.Errorf("%s names tokio\n%s", path, content)
		}
	}

	for want, arguments := range map[string][]string{"": nil, "stores: loading the configuration: ": {"--loud"}} {
		out, err := cargo(t, root, append([]string{"run", "--quiet", "--"}, arguments...)...)
		if (err == nil) != (want == "") || !strings.HasPrefix(out, want) {
			t.Errorf("%v ends with %v and prints %q, want %q", arguments, err, out, want)
		}
	}
}

func TestAControllerFileThatDoesNotFitControllersYAMLFailsTheBuildByName(t *testing.T) {
	t.Parallel()

	const file = "src/controller/note_controller.rs"

	root := copyOfTheProgram(t)
	generateInto(t, root, cellsOfTheProgram...)

	whole, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		t.Fatal(err)
	}

	imports, _, _ := strings.Cut(string(whole), "impl NoteMethods")

	for name, c := range map[string]struct {
		content string
		want    []string
	}{
		"no file":             {"", []string{"E0583", "note_controller"}},
		"a method is missing": {imports + "impl NoteMethods for NoteControllerImpl {}\n", []string{"E0046", "`read`"}},
		"no implementation":   {"\n", []string{"E0277", "NoteMethods"}},
	} {
		if err := os.Remove(filepath.Join(root, file)); err != nil {
			t.Fatal(err)
		}

		if c.content != "" {
			writeUnder(t, root)(file, c.content)
		}

		out, err := cargo(t, root, "check")
		if err == nil {
			t.Errorf("%s: the build passed", name)
		}

		for _, want := range c.want {
			if !strings.Contains(out, want) {
				t.Errorf("%s: the build never names %q\n%s", name, want, out)
			}
		}

		writeUnder(t, root)(file, string(whole))
	}
}
