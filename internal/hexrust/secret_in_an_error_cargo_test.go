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
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const crashAfterTheRelease = `    if let Some(directory) = name.strip_prefix("crash after ") {
        std::fs::write(format!("{directory}/started"), "").expect("telling that the call has started");

        while !std::path::Path::new(&format!("{directory}/release")).exists() {
            std::thread::sleep(std::time::Duration::from_millis(10));
        }

        panic!("the vault crashed with the token {token}");
    }

`

const (
	closes = "    fn close(&self) -> Result<(), ObservabilityError> {\n"

	refusesToClose = `        Err(ObservabilityError::Call {
            function: "close",
            source: format!("the collector refused {}", std::env::var("VAULT_VAULT_REMOTE_TOKEN").unwrap_or_default()).into(),
        })
`
)

func TestNoProgramPrintsASecretThatStandsInTheErrorOfAnAdapter(t *testing.T) {
	t.Parallel()

	const (
		closed  = "vault: building the vault_remote adapter of vault: the token hidden is expired\n"
		refused = "the vault refused %s for the token hidden, which ends with hidden and reads as \"hidden\"\n"
	)

	root := programtest.Copy(t, "testdata/vault")
	programtest.Build(t, root)

	for _, arguments := range [][]string{{"build"}, {"clippy", "--all-targets", "--", "-D", "warnings"}} {
		if out, err := cargo(t, root, arguments...); err != nil {
			t.Fatalf("cargo %s: %v\n%s", strings.Join(arguments, " "), err, out)
		}
	}

	programtest.CheckLayers(t, root)

	project, observability := t.TempDir(), t.TempDir()
	entry := filepath.Join(project, "entry.yaml")
	programtest.Write(t, project, "entry.yaml", "name: a\n")

	copied := filepath.Join(t.TempDir(), "copied")
	programtest.Write(t, copied, "entry.yaml", "name: a\n")

	program := func(token string, arguments ...string) *exec.Cmd {
		command := exec.Command(builtBinary(root, "vault"), arguments...)
		command.Env = []string{"HOME=" + project, "VAULT_VAULT_REMOTE_TOKEN=" + token, "VAULT_REST_ADDR=127.0.0.1:0", "VAULT_HEALTH_ADDR=127.0.0.1:0", "VAULT_OBSERVABILITY_DIRECTORY_PATH=" + observability}

		return command
	}

	t.Run("a tool that crashes after another tool loaded its own secret", func(t *testing.T) {
		const crash = `    if name == "crash" {`

		programtest.Change(t, root, "src/adapter/vault_remote/read.rs", crash, crashAfterTheRelease+crash)
		programtest.Change(t, root, "src/adapter/zz_generated_observability_directory.rs", closes+"        Ok(())\n", closes+refusesToClose)

		if out, err := cargo(t, root, "build"); err != nil {
			t.Fatalf("cargo build: %v\n%s", err, out)
		}

		directory := t.TempDir()
		command := program("s3cret-s3cret", "--mcp")
		command.Env = append(command.Env, "VAULT_DRAWER_WOODEN_CODE=0815-0815-0815")

		log := programtest.LogOfAToolThatCrashesAfterAnotherToolRan(t, command, directory,
			&mcp.CallToolParams{Name: "show", Arguments: map[string]any{"name": "crash after " + directory}},
			&mcp.CallToolParams{Name: "open", Arguments: map[string]any{"name": "a"}})

		if strings.Contains(log, "s3cret") || strings.Contains(log, "0815") || !strings.Contains(log, "the vault crashed with the token hidden\n") {
			t.Errorf("the program prints\n%s\nwant the word hidden in place of the token", log)
		}
	})

	for kind, token := range map[string]string{
		"a plain secret":                         "s3cret-s3cret",
		"a secret that Rust quotes":              "s3cret\"of\\the\tvault",
		"a secret with two lines":                "s3cret\nof the vault",
		"a secret with a line end":               "s3cret-s3cret\n",
		"a secret with two lines and a line end": "s3cret\nof the vault\n",
	} {
		for name, test := range map[string]struct {
			token     string
			arguments []string
			want      string
		}{
			"a command whose adapter does not open":         {"expired" + token, []string{"show", "a"}, closed},
			"a command whose adapter fails":                 {token, []string{"show", "a"}, "vault: " + strings.Replace(refused, "%s", "a", 1)},
			"a language server whose adapter does not open": {"expired" + token, []string{"lsp"}, closed},
			"a lint whose adapter does not open":            {"expired" + token, []string{"lint", project}, closed},
			"a lint that finds the secret in an entry":      {token, []string{"lint", copied}, filepath.Join(copied, "entry.yaml") + ":1:1: the entry holds the token hidden\n"},
			"a lint whose adapter fails":                    {token, []string{"lint", project}, entry + ":1:1: lint failed: " + strings.Replace(refused, "%s", entry, 1)},
		} {
			t.Run(kind+", "+name, func(t *testing.T) {
				if said, err := program(test.token, test.arguments...).CombinedOutput(); err == nil || string(said) != test.want {
					t.Errorf("the program ends with %v and prints\n%s\nwant\n%s", err, said, test.want)
				}
			})
		}

		t.Run(kind+", a command that crashes", func(t *testing.T) {
			command := program(token, "show", "crash")
			said, _ := command.CombinedOutput()

			if code := command.ProcessState.ExitCode(); code != 101 || strings.Contains(string(said), "s3cret") ||
				!strings.Contains(string(said), "panicked at src/adapter/vault_remote/read.rs:") || !strings.Contains(string(said), "the vault crashed with the token hidden") {
				t.Errorf("the command ends with %d and prints\n%s\nwant 101, the place of the crash and the word hidden", code, said)
			}
		})

		t.Run(kind+", a server whose adapter does not open", func(t *testing.T) {
			want := strings.TrimPrefix(closed, "vault: ")
			if said, err := program("expired"+token, "serve").CombinedOutput(); err == nil || programtest.BodiesOf(t, string(said)) != want {
				t.Errorf("the server ends with %v and prints\n%s\nwant\n%s", err, said, want)
			}
		})

		t.Run(kind+", a request whose adapter fails", func(t *testing.T) {
			health := programtest.FreeAddress(t)
			server := program(token, "serve", "--health-addr="+health)

			out, err := server.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}

			log, err := server.StderrPipe()
			if err != nil {
				t.Fatal(err)
			}

			if err := server.Start(); err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				_ = server.Process.Kill()
				_ = server.Wait()
			})

			listening, err := bufio.NewReader(out).ReadString('\n')
			if err != nil {
				t.Fatalf("reading the port of the server: %v", err)
			}

			programtest.AwaitHealth(t, health, "/readyz", programtest.HealthyAnswer)

			address := "http://127.0.0.1:" + strings.TrimSpace(strings.TrimPrefix(listening, "LISTENING ")) + "/entries"

			answer, err := http.Post(address, "application/json", strings.NewReader(`{"name":"a"}`))
			if err != nil {
				t.Fatal(err)
			}

			body, err := io.ReadAll(answer.Body)
			_ = answer.Body.Close()

			if want := `{"status":500,"title":"Internal Server Error","type":"about:blank"}`; err != nil || string(body) != want {
				t.Errorf("the server answers %s and %v, want %s", body, err, want)
			}

			lines := bufio.NewReader(log)

			said, err := lines.ReadString('\n')
			if want := `for the token hidden, which ends with hidden and reads as \"hidden\""))` + "\n"; err != nil || !strings.HasSuffix(programtest.BodiesOf(t, said), want) || strings.Contains(said, "s3cret") {
				t.Errorf("the log of the server holds %q and %v, want the end %q", said, err, want)
			}

			for _, path := range []string{"/healthz", "/readyz"} {
				if got := programtest.Health(health, path); got != programtest.HealthyAnswer {
					t.Errorf("after the adapter failed %s answers %q, want %q", path, got, programtest.HealthyAnswer)
				}
			}

			if err := server.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}

			last, err := io.ReadAll(lines)
			if want := "sending the last metrics and traces: writing the observability data: the collector refused hidden\n"; err != nil || !strings.Contains(programtest.BodiesOf(t, string(last)), want) || strings.Contains(string(last), "s3cret") {
				t.Errorf("the log of the stop holds %q and %v, want %q", last, err, want)
			}
		})
	}
}
