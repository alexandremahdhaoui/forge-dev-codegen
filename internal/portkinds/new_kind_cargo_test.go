package portkinds

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
)

const newKindRest = `
openapi: 3.1.0
info:
  title: Sample API
  version: 1.0.0
paths:
  /weather:
    get:
      operationId: getWeather
      x-controller: weather
      x-ports:
        - kind: readTemperature
          name: Thermometer
          adapters: [fixed]
          spec: { temperature: Temperature, fixed: { place: harbour } }
        - kind: rollDice
          name: Dice
          adapters: [loaded]
      responses:
        "200":
          description: The temperature
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Temperature"
components:
  schemas:
    Temperature:
      type: object
      required: [celsius]
      properties:
        celsius:
          type: integer
`

const newKindProto = `syntax = "proto3";

package sample.udp.v1;

service Table {
  rpc Throw(Player) returns (Shown);
}

message Player {
  string name = 1;
}

message Shown {
  uint64 face = 1;
}
`

const newKindCell = `layout:
  cell: udp
  ports:
    - name: Dice
      kind: rollDice
      adapters: [loaded]
`

const newKindManifest = `[workspace]

[package]
name = "sample"
version = "0.1.0"
edition = "2021"

[dependencies]
axum = "0.8.9"
prost = "0.14.4"
serde = { version = "1.0.229", features = ["derive"] }
serde_json = "1.0.151"
thiserror = "2.0.20"
tokio = { version = "1.53.1", features = ["full"] }

[dev-dependencies]
mockall = "0.15.0"
`

const newKindRestController = `use crate::rest::controller::{WeatherController, WeatherControllerError, WeatherControllerImpl};
use crate::rest::types::temperature::Temperature;

impl WeatherController for WeatherControllerImpl {
    fn get_weather(&self) -> Result<Temperature, WeatherControllerError> {
        let _ = self.dice.roll();

        Ok(self.thermometer.read("harbour")?)
    }
}
`

const newKindUdpController = `use crate::udp::controller::{TableController, TableControllerError, TableControllerImpl};
use crate::udp::types::context::Context;
use crate::udp::types::table_messages::{Player, Shown};

impl TableController for TableControllerImpl {
    fn throw(&self, _request: Player, _context: &Context) -> Result<Shown, TableControllerError> {
        Ok(Shown {
            face: self.dice.roll(),
        })
    }
}
`

func overlayOfTheNewKinds(t *testing.T) string {
	t.Helper()

	here, err := filepath.Abs(".")
	if err != nil {
		t.Fatalf("finding the package directory: %v", err)
	}

	replaced := map[string]string{}
	source := filepath.Join(here, "testdata", "newkind")

	err = filepath.WalkDir(source, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		relative, err := filepath.Rel(source, file)
		replaced[filepath.Join(here, relative)] = file

		return err
	})
	if err != nil {
		t.Fatalf("listing the new kinds: %v", err)
	}

	body, err := json.Marshal(map[string]interface{}{"Replace": replaced})
	if err != nil {
		t.Fatalf("writing the overlay: %v", err)
	}

	file := filepath.Join(t.TempDir(), "overlay.json")
	writeFile(t, file, string(body))

	return file
}

func TestANewKindDirectoryReachesTheRestTheUdpAndTheVectorsGeneratorWithNoOtherChange(t *testing.T) {
	t.Parallel()

	crate := t.TempDir()

	writeFile(t, filepath.Join(crate, "Cargo.toml"), newKindManifest+rustlayers.CargoFeatures())
	writeFile(t, filepath.Join(crate, "rest.yaml"), newKindRest)
	writeFile(t, filepath.Join(crate, "udp.proto"), newKindProto)
	writeFile(t, filepath.Join(crate, "src", "lib.rs"), "pub mod rest;\npub mod udp;\n")
	writeFile(t, filepath.Join(crate, "src", "udp", "forge-dev.yaml"), newKindCell)

	probe := exec.Command("go", "run", "-overlay", overlayOfTheNewKinds(t), "./probe", crate)
	probe.Env = append(os.Environ(), "GOFLAGS=")

	out, err := probe.CombinedOutput()
	if err != nil {
		t.Fatalf("generating with two new kind directories: %v\n%s", err, out)
	}

	if want := "{Trait:Dice Module:udp::port::dice Method:roll Returns:u64}"; !strings.Contains(string(out), want) {
		t.Errorf("the vectors generator found the seeded port %s, want %s", out, want)
	}

	writeFile(t, filepath.Join(crate, "src", "rest", "controller", "weather_controller.rs"), newKindRestController)
	writeFile(t, filepath.Join(crate, "src", "udp", "controller", "table_controller.rs"), newKindUdpController)

	for _, file := range []string{
		"src/rest/port/zz_generated_thermometer.rs",
		"src/rest/adapter/zz_generated_thermometer_fixed.rs",
		"src/rest/adapter/zz_generated_dice_loaded.rs",
		"src/udp/port/zz_generated_dice.rs",
		"src/udp/adapter/zz_generated_dice_loaded.rs",
	} {
		if _, err := os.Stat(filepath.Join(crate, file)); err != nil {
			t.Errorf("the generators never wrote %s: %v", file, err)
		}
	}

	runCargo(t, crate, "clippy", "--all-targets", "--", "-D", "warnings")
}
