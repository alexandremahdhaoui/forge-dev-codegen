package vectorsrust_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorsrust"
)

const clientGateCrateManifest = `[workspace]

[package]
name = "songe-combat"
version = "0.1.0"
edition = "2021"
build = "build.rs"

[dependencies]
anyhow = "1"
prost = "0.14"
serde = { version = "1", features = ["derive"] }
serde_json = "1"
thiserror = "2"
tokio = { version = "1", features = ["full"] }
tonic = "0.14"
tonic-prost = "0.14"

[dev-dependencies]
mockall = "0.15"
tower = "0.5"

[build-dependencies]
protox = "0.9"
tonic-prost-build = "0.14"
`

const clientGateBuildScript = `include!("src/world_client/zz_generated_build.rs");

fn main() -> Result<(), Box<dyn std::error::Error>> {
    build_world_client()
}
`

const clientGateCrateLib = `pub mod udp;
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

func TestTheClientGateVectorsPassAgainstTheGeneratedSessionCellAndAMockedGate(t *testing.T) {
	t.Parallel()

	cargo := cargoOnPath(t)
	root := standUpClientGateCrate(t, worldProto)

	grant, err := vectorsrust.GrantOfCell(root, "udp")
	if err != nil {
		t.Fatalf("reading the grant: %v", err)
	}

	files, err := vectorsrust.Generate(nil, casesOf(clientGateCases), clientGateOptions(grant))
	if err != nil {
		t.Fatalf("generating the vectors: %v", err)
	}

	for _, f := range files {
		writeFile(t, root, f.Path, f.Content)
	}

	writeFile(t, root, "Cargo.toml", clientGateCrateManifest+layerFeatures)
	writeFile(t, root, "build.rs", clientGateBuildScript)
	writeFile(t, root, "src/lib.rs", clientGateCrateLib)
	writeFile(t, root, "src/udp/controller/combat_datagram_controller.rs", clientGateControllerImpl)

	out, err := runCargo(t, root, cargo, "test", "--test", "zz_generated_vectors")
	if err != nil {
		t.Fatalf("cargo test: %v\n%s", err, out)
	}

	for _, want := range []string{
		"udp_a_hello_the_world_admits_is_welcomed_at_the_granted_place ... ok",
		"udp_a_turn_after_an_admitted_hello_comes_back ... ok",
		"udp_a_hello_the_world_refuses_is_dropped ... ok",
		"udp_a_hello_again_from_a_new_address_is_admitted_with_its_grant ... ok",
		"udp_the_state_reaches_an_admitted_session_on_a_tick ... ok",
	} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("the vector %q never passed\n%s", want, out)
		}
	}

	out, err = runCargo(t, root, cargo, "clippy", "--all-targets", "--", "-D", "warnings")
	if err != nil {
		t.Fatalf("cargo clippy: %v\n%s", err, out)
	}
}
