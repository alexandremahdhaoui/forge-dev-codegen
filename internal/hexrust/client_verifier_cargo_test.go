package hexrust_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
)

const clientVerifierCrateManifest = `[workspace]

[package]
name = "songe-hello"
version = "0.1.0"
edition = "2021"
build = "zz_generated_build.rs"

[[bin]]
name = "songe-hello-node"
path = "src/bin/zz_generated_songe_hello_node.rs"

[dependencies]
anyhow = "1"
axum = "0.8"
http-body-util = { version = "0.1", features = ["channel"] }
prost = "0.14"
reqwest = { version = "0.13", default-features = false, features = ["json", "rustls"] }
rusqlite = { version = "0.40", features = ["bundled"] }
serde = { version = "1", features = ["derive"] }
serde_json = "1"
songe-common = { path = "SONGE_COMMON_DIR" }
thiserror = "2"
tokio = { version = "1", features = ["full"] }
tonic = "0.14"
tonic-prost = "0.14"

[dev-dependencies]
mockall = "0.15"

[build-dependencies]
protox = "0.9"
tonic-prost-build = "0.14"
`

const clientVerifierConfigLoader = `#[derive(Debug)]
pub struct ConfigError {
    message: String,
}

impl std::fmt::Display for ConfigError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "{}", self.message)
    }
}

impl std::error::Error for ConfigError {}

pub struct SongeHelloConfig {
    pub greeting_store: String,
    pub sqlite_path: String,
    pub ticket_verifier: String,
    pub ticket_verifier_secret_secret: String,
    pub ticket_verifier_secret_id: String,
    pub identity_client: String,
    pub identity_client_endpoint: String,
    pub greeting_event_subscribe: String,
    pub driver_rest: bool,
    pub rest_addr: String,
}

impl SongeHelloConfig {
    pub fn load(args: &[String]) -> Result<Self, ConfigError> {
        if let Some(arg) = args.first() {
            return Err(ConfigError {
                message: format!("reading {arg:?}: this loader takes no argument"),
            });
        }

        Ok(Self {
            greeting_store: "sqlite".to_string(),
            sqlite_path: ":memory:".to_string(),
            ticket_verifier: "ticket_verifier_client".to_string(),
            ticket_verifier_secret_secret: String::new(),
            ticket_verifier_secret_id: String::new(),
            identity_client: "identity_client".to_string(),
            identity_client_endpoint: "http://127.0.0.1:50051".to_string(),
            greeting_event_subscribe: "memory".to_string(),
            driver_rest: true,
            rest_addr: "127.0.0.1:0".to_string(),
        })
    }
}
`

func TestACrateWithTheSecretAndTheClientTicketVerifierAndAnIdentityClientCellCompilesAndPassesClippy(t *testing.T) {
	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Fatalf("this proof runs cargo and never skips, and cargo is not on PATH: %v", err)
	}

	root := standUpClientVerifierCells(t, true)
	write := writeUnder(t, root)

	files, err := generateClientVerifier(t, root, crateports.RootPort{
		Adapters: []string{"secret", "client"},
		Client:   verifyTicketClient(),
	})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range files {
		if strings.HasSuffix(f.Path, ".rs") {
			write(f.Path, f.Content)
		}
	}

	write("Cargo.toml", strings.ReplaceAll(clientVerifierCrateManifest, "SONGE_COMMON_DIR", songeCommonDir(t)))
	write("src/config/zz_generated_config.rs", clientVerifierConfigLoader)
	write("src/rest/controller/greeting_controller.rs", guardedControllerImpl)

	out, err := runCargo(t, cargo, root, "clippy", "--workspace", "--all-targets", "--", "-D", "warnings")
	if err != nil {
		t.Fatalf("cargo clippy: %v\n%s", err, out)
	}

	checkRustfmt(t, filepath.Join(root, "src", "adapter", "zz_generated_ticket_verifier_client.rs"))
}

func checkRustfmt(t *testing.T, path string) {
	t.Helper()

	rustfmt, err := exec.LookPath("rustfmt")
	if err != nil {
		t.Fatalf("this proof runs rustfmt and never skips, and rustfmt is not on PATH: %v", err)
	}

	out, err := exec.Command(rustfmt, "--check", "--edition", "2021", path).CombinedOutput()
	if err != nil {
		t.Fatalf("rustfmt finds %s unformatted: %v\n%s", path, err, out)
	}
}
