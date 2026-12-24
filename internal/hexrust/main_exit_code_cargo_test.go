package hexrust_test

import (
	"bufio"
	"bytes"
	"errors"
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const lineCellManifest = `version: "1"
cell: line
generator: line-cell
provides:
  drivers:
    - name: line
      type: LineDriver
      module: line::driver::line_driver
      requires: [LineController]
      config:
        addr: { type: string, default: "127.0.0.1:0" }
    - name: spare
      type: LineDriver
      module: line::driver::line_driver
      requires: [LineController]
      config:
        addr: { type: string, default: "127.0.0.1:0" }
  controllers:
    - trait: LineController
      impl: LineControllerImpl
      module: line::controller
      ports: []
requires:
  ports: []
`

const lineWiring = `binary: line-node
drivers:
  line: { enabled: true }
  spare: { enabled: true }
`

const lineCrateManifest = `[workspace]

[package]
name = "line-service"
version = "0.1.0"
edition = "2021"

[[bin]]
name = "line-node"
path = "src/bin/zz_generated_line_node.rs"

[dependencies]
anyhow = "1"
thiserror = "2"
tokio = { version = "1", features = ["full"] }

[lints.rust]
warnings = "deny"
`

const lineConfigLoader = `#[derive(Debug, thiserror::Error)]
#[error("reading {argument:?}: it names no key")]
pub struct ConfigError {
    argument: String,
}

pub struct LineServiceConfig {
    pub driver_line: bool,
    pub driver_spare: bool,
    pub line_addr: String,
    pub spare_addr: String,
}

impl LineServiceConfig {
    pub fn load(args: &[String]) -> Result<Self, ConfigError> {
        let mut config = Self {
            driver_line: true,
            driver_spare: true,
            line_addr: "127.0.0.1:0".to_string(),
            spare_addr: "127.0.0.1:0".to_string(),
        };

        for arg in args {
            match arg.trim_start_matches("--").split_once('=') {
                Some(("driver_line", value)) => config.driver_line = value == "true",
                Some(("driver_spare", value)) => config.driver_spare = value == "true",
                Some(("line_addr", value)) => config.line_addr = value.to_string(),
                _ => {
                    return Err(ConfigError {
                        argument: arg.clone(),
                    })
                }
            }
        }

        Ok(config)
    }
}
`

const lineControllerSource = `#[derive(Debug, thiserror::Error)]
#[error("the peer sent {line:?}")]
pub struct LineControllerError {
    line: String,
}

pub trait LineController {
    fn receive(&self, line: &str) -> Result<(), LineControllerError>;
}

pub struct LineControllerPorts {}

pub struct LineControllerImpl {}

impl LineControllerImpl {
    pub fn new(_ports: LineControllerPorts) -> Self {
        Self {}
    }
}

impl LineController for LineControllerImpl {
    fn receive(&self, line: &str) -> Result<(), LineControllerError> {
        match line {
            "end" => Ok(()),
            "panic" => panic!("the peer asked for a panic"),
            other => Err(LineControllerError {
                line: other.to_string(),
            }),
        }
    }
}
`

const lineDriverSource = `use std::sync::Arc;

use tokio::io::{AsyncBufReadExt, BufReader};

use crate::line::controller::{LineController, LineControllerError};

#[derive(Debug, thiserror::Error)]
pub enum LineDriverError {
    #[error("listening on {address}")]
    Listen {
        address: String,
        #[source]
        source: std::io::Error,
    },
    #[error("the driver is not bound")]
    NotBound,
    #[error("accepting a peer")]
    Accept {
        #[source]
        source: std::io::Error,
    },
    #[error("handling a line")]
    Handle {
        #[source]
        source: LineControllerError,
    },
}

pub struct LineDriverConfig {
    pub addr: String,
}

pub struct LineDriver {
    config: LineDriverConfig,
    controller: Arc<dyn LineController + Send + Sync>,
    listener: Option<tokio::net::TcpListener>,
}

impl LineDriver {
    pub fn new(config: LineDriverConfig, controller: Arc<dyn LineController + Send + Sync>) -> Self {
        Self {
            config,
            controller,
            listener: None,
        }
    }

    pub async fn bind(&mut self) -> Result<(), LineDriverError> {
        let listener = tokio::net::TcpListener::bind(&self.config.addr)
            .await
            .map_err(|source| LineDriverError::Listen {
                address: self.config.addr.clone(),
                source,
            })?;

        self.listener = Some(listener);

        Ok(())
    }

    pub fn announce(&self) -> Result<(), LineDriverError> {
        let listener = self.listener.as_ref().ok_or(LineDriverError::NotBound)?;
        let address = listener
            .local_addr()
            .map_err(|source| LineDriverError::Accept { source })?;

        println!("LISTENING {address}");

        Ok(())
    }

    pub async fn serve(self) -> Result<(), LineDriverError> {
        let listener = self.listener.ok_or(LineDriverError::NotBound)?;
        let (stream, _peer) = listener
            .accept()
            .await
            .map_err(|source| LineDriverError::Accept { source })?;

        let mut line = String::new();
        BufReader::new(stream)
            .read_line(&mut line)
            .await
            .map_err(|source| LineDriverError::Accept { source })?;

        self.controller
            .receive(line.trim())
            .map_err(|source| LineDriverError::Handle { source })
    }
}
`

const serverStopTimeout = 10 * time.Second

func buildCrate(t *testing.T, root, binary string) string {
	t.Helper()

	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Skip("cargo is not on PATH")
	}

	out, err := runCargo(t, cargo, root, "build", "--all-targets")
	if err != nil {
		skipOnNetwork(t, out, err)
		t.Fatalf("cargo build: %v\n%s", err, out)
	}

	return filepath.Join(root, "target", "debug", binary)
}

func lineNode(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	write := writeUnder(t, root)

	write(filepath.Join("src", "line", hexrust.CellConfigFile), "name: line-service\nkind: line\n")
	write(filepath.Join("src", "line", cellmanifest.FileName), lineCellManifest)
	write("src/line/mod.rs", "pub mod controller;\npub mod driver;\n")
	write("src/line/driver/mod.rs", "pub mod line_driver;\n")
	write("src/line/driver/line_driver.rs", lineDriverSource)
	write("src/line/controller.rs", lineControllerSource)

	files, err := hexrust.Generate(hexrust.Options{
		Service: "line-service",
		SrcDir:  root,
		Cells:   []string{"line"},
		Wiring:  []byte(lineWiring),
	})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range files {
		write(f.Path, f.Content)
	}

	write("Cargo.toml", lineCrateManifest+layerFeatures)
	write("src/config/zz_generated_config.rs", lineConfigLoader)

	return buildCrate(t, root, "line-node")
}

func exitCode(t *testing.T, err error) int {
	t.Helper()

	if err == nil {
		return 0
	}

	var exited *exec.ExitError
	if !errors.As(err, &exited) {
		t.Fatalf("the program never exited on its own: %v", err)
	}

	return exited.ExitCode()
}

func sendToTheFirstServer(t *testing.T, binary, line string, args ...string) (int, string) {
	t.Helper()

	cmd := exec.Command(binary, args...)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("reading the node stdout: %v", err)
	}

	if err := cmd.Start(); err != nil {
		t.Fatalf("starting the node: %v", err)
	}

	timer := time.AfterFunc(serverStopTimeout, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()

	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() {
		t.Fatalf("the node announced no server\n%s", stderr.String())
	}

	address := strings.TrimPrefix(scanner.Text(), "LISTENING ")

	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatalf("dialing the server at %q: %v", address, err)
	}

	if _, err := conn.Write([]byte(line + "\n")); err != nil {
		t.Fatalf("writing %q to the server: %v", line, err)
	}

	for scanner.Scan() {
		continue
	}

	waited := cmd.Wait()
	_ = conn.Close()

	return exitCode(t, waited), stderr.String()
}

func TestAServerThatFailsWhileRunningStopsTheProgramWithExitCodeOneAndTheWholeErrorChain(t *testing.T) {
	t.Parallel()

	binary := lineNode(t)

	servers := map[string][]string{
		"the failing server runs alone":          {"--driver_spare=false"},
		"another server keeps running beside it": {},
	}

	for name, args := range servers {
		t.Run(name, func(t *testing.T) {
			code, stderr := sendToTheFirstServer(t, binary, "break", args...)

			if code != 1 {
				t.Errorf("the program returned exit code %d, want 1\n%s", code, stderr)
			}

			want := `line-node: serving the line driver: handling a line: the peer sent "break"`
			if strings.TrimSpace(stderr) != want {
				t.Errorf("stderr\n got %q\nwant %q", stderr, want)
			}
		})
	}
}

func TestAServerThatPanicsStopsTheProgramWithExitCodeOne(t *testing.T) {
	t.Parallel()

	binary := lineNode(t)

	code, stderr := sendToTheFirstServer(t, binary, "panic")

	if code != 1 {
		t.Errorf("the program returned exit code %d, want 1\n%s", code, stderr)
	}

	if !strings.Contains(stderr, "line-node: joining a driver: ") {
		t.Errorf("stderr never names the joined driver\n%s", stderr)
	}
}

func TestAProgramWhoseOnlyServerEndsWithoutAnErrorReturnsExitCodeZero(t *testing.T) {
	t.Parallel()

	binary := lineNode(t)

	code, stderr := sendToTheFirstServer(t, binary, "end", "--driver_spare=false")

	if code != 0 || stderr != "" {
		t.Errorf("the program returned exit code %d, want 0\n%s", code, stderr)
	}
}

func TestAnArgumentOfAServiceThatIsNotUTF8IsRefusedByItsPlaceAndNeverPrinted(t *testing.T) {
	t.Parallel()

	binary := lineNode(t)

	out, err := exec.Command(binary, "--driver_spare=false", "--line_addr=typed\xff").CombinedOutput()

	want := "line-node: reading the argument 2: it is not UTF-8 text\n"
	if code := exitCode(t, err); code != 1 || string(out) != want {
		t.Errorf("the program returned exit code %d, want 1\n got %q\nwant %q", code, out, want)
	}
}

func TestAServerThatCannotStartReturnsExitCodeOneAndTheWholeErrorChain(t *testing.T) {
	t.Parallel()

	binary := lineNode(t)

	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("taking an address: %v", err)
	}
	defer func() { _ = taken.Close() }()

	address := taken.Addr().String()

	out, err := exec.Command(binary, "--line_addr="+address).CombinedOutput()
	if code := exitCode(t, err); code != 1 {
		t.Errorf("the program returned exit code %d, want 1\n%s", code, out)
	}

	want := "line-node: binding the line driver, which reads --line-addr, LINE_NODE_LINE_ADDR or the config file: listening on " + address + ": Address already in use"
	if !strings.HasPrefix(string(out), want) {
		t.Errorf("stderr\n got %q\nwant %q", out, want)
	}
}
