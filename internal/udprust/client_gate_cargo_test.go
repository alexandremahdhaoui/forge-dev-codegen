package udprust_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargotest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/udprust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const clientGateCrateManifest = `[workspace]

[package]
name = "songe-combat"
version = "0.1.0"
edition = "2021"
build = "build.rs"

[dependencies]
prost = "0.14"
serde = { version = "1", features = ["derive"] }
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

const clientGateBuildScript = `include!("src/world_client/zz_generated_build.rs");

fn main() -> Result<(), Box<dyn std::error::Error>> {
    build_world_client()
}
`

const clientGateLib = `pub mod udp;
pub mod world_client;
`

const clientGateControllerImpl = `use crate::udp::controller::{
    CombatDatagramController, CombatDatagramControllerError, CombatDatagramControllerImpl,
};
use crate::udp::types::combat_datagram_messages::{Hello, State, Turn, Welcome};
use crate::udp::types::combat_datagram_push::CombatDatagramPush;
use crate::udp::types::context::Context;
use crate::world_client::types::world_messages::VerifyAdmissionReply;

impl CombatDatagramController for CombatDatagramControllerImpl {
    fn hello(
        &self,
        request: Hello,
        context: &Context,
        grant: &VerifyAdmissionReply,
    ) -> Result<Welcome, CombatDatagramControllerError> {
        let _ = (request, context);

        Ok(Welcome {
            place: grant.place.clone(),
        })
    }

    fn turn(&self, request: Turn, context: &Context) -> Result<Turn, CombatDatagramControllerError> {
        let _ = context;

        Ok(request)
    }

    fn on_tick(&self) -> Result<(), CombatDatagramControllerError> {
        self.combat_datagram_broadcast
            .send_all(CombatDatagramPush::State(State { tick: 1 }))?;

        Ok(())
    }
}
`

const clientGateRustTest = `use std::net::SocketAddr;
use std::sync::Arc;

use songe_combat::udp::adapter::combat_datagram_session_gate_client::{
    CombatDatagramSessionGateClient, CombatDatagramSessionGateClientConfig,
};
use songe_combat::udp::port::combat_datagram_session_gate::CombatDatagramSessionGate;
use songe_combat::udp::types::admission::Admission;
use songe_combat::udp::types::combat_datagram_messages::Hello;
use songe_combat::world_client::port::world_client::{WorldClient, WorldClientError};
use songe_combat::world_client::types::world_messages::{
    RefreshPresenceReply, RefreshPresenceRequest, VerifyAdmissionReply, VerifyAdmissionRequest,
};

type Answer = fn(VerifyAdmissionRequest) -> Result<VerifyAdmissionReply, WorldClientError>;

struct World {
    answer: Answer,
}

impl WorldClient for World {
    fn verify_admission(
        &self,
        request: VerifyAdmissionRequest,
    ) -> Result<VerifyAdmissionReply, WorldClientError> {
        (self.answer)(request)
    }

    fn refresh_presence(
        &self,
        _request: RefreshPresenceRequest,
    ) -> Result<RefreshPresenceReply, WorldClientError> {
        Ok(RefreshPresenceReply { absent: Vec::new() })
    }
}

fn gate(answer: Answer) -> CombatDatagramSessionGateClient {
    CombatDatagramSessionGateClient::new(
        CombatDatagramSessionGateClientConfig {},
        Arc::new(World { answer }),
    )
}

fn hello() -> Hello {
    Hello {
        secret: "open".to_string(),
        character_id: "hero".to_string(),
        level: 3,
    }
}

fn glade() -> VerifyAdmissionReply {
    VerifyAdmissionReply {
        world_instance: "w1".to_string(),
        place: "glade".to_string(),
        account_id: "a1".to_string(),
    }
}

fn peer() -> SocketAddr {
    "127.0.0.1:9".parse().expect("an address")
}

#[test]
fn an_admitted_hello_sends_the_mapped_fields_and_hands_the_reply_as_the_grant() {
    let admission = gate(|request| {
        assert_eq!(request.secret, "open");
        assert_eq!(request.character_id, "hero");

        Ok(glade())
    })
    .admit(&[0u8; 16], &hello(), peer())
    .expect("an admission");

    assert_eq!(admission, Admission::Admitted { grant: glade() });
}

#[test]
fn a_detailed_world_error_refuses_the_hello_with_the_status_message() {
    let admission = gate(|_request| {
        Err(WorldClientError::NotFound {
            operation: "VerifyAdmission".to_string(),
            message: "no admission for hero".to_string(),
        })
    })
    .admit(&[0u8; 16], &hello(), peer())
    .expect("an answer");

    assert_eq!(
        admission,
        Admission::Refused {
            reason: "no admission for hero".to_string()
        }
    );
}

#[test]
fn a_runtime_world_error_is_the_gate_error() {
    let error = gate(|_request| {
        Err(WorldClientError::Runtime {
            operation: "VerifyAdmission".to_string(),
            message: "world is down".to_string(),
            source: None,
        })
    })
    .admit(&[0u8; 16], &hello(), peer())
    .expect_err("a gate error");

    assert!(error.to_string().starts_with("admitting session"), "{error}");
}
`

func TestASessionCellWithAClientGateAndAWorldClientCellCompilesAndPassesClippy(t *testing.T) {
	t.Parallel()

	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Fatalf("this proof runs cargo and never skips, and cargo is not on PATH: %v", err)
	}

	root := t.TempDir()
	write := writeUnder(t, root)

	for _, f := range worldClientFiles(t) {
		if f.Path != cellmanifest.FileName {
			write(filepath.Join("src", "world_client", f.Path), f.Content)
		}
	}

	files, err := udprust.Generate([]byte(combatProto), clientGateOptions(t, []string{udprust.GateAdapterClient}, worldClientBlock()))
	if err != nil {
		t.Fatalf("generating the session cell: %v", err)
	}

	for _, f := range files {
		if !strings.HasSuffix(f.Path, ".yaml") {
			write(filepath.Join("src", "udp", f.Path), f.Content)
		}
	}

	write("Cargo.toml", clientGateCrateManifest+layerFeatures)
	write("build.rs", clientGateBuildScript)
	write("src/lib.rs", clientGateLib)
	write("src/udp/controller/combat_datagram_controller.rs", clientGateControllerImpl)
	write("tests/client_gate.rs", clientGateRustTest)
	for _, args := range [][]string{
		{"clippy", "--all-targets", "--", "-D", "warnings"},
		{"test", "--test", "client_gate"},
	} {
		cargotest.ShareLibraries(t, root, args[0])

		cmd := exec.Command(cargo, args...)
		cmd.Dir = root

		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("cargo %v: %v\n%s", args, err, out)
		}
	}

	rustfmt, err := exec.LookPath("rustfmt")
	if err != nil {
		t.Fatalf("this proof runs rustfmt and never skips, and rustfmt is not on PATH: %v", err)
	}

	adapter := filepath.Join(root, "src", "udp", "adapter", "zz_generated_combat_datagram_session_gate_client.rs")

	out, err := exec.Command(rustfmt, "--check", "--edition", "2021", adapter).CombinedOutput()
	if err != nil {
		t.Fatalf("rustfmt finds the gate client adapter unformatted: %v\n%s", err, out)
	}
}
