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

package udprust_test

import (
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const shownMessages = `
#[cfg(test)]
mod shown {
    use super::wire::{Count, Hello, Measures, Move, Place};

    #[test]
    fn a_message_hides_the_fields_that_the_type_of_the_controller_hides() {
        let place = || Some(Place { name: "Ada".to_string(), height: 3 });
        assert_eq!(
            format!("{:?}", Move { mood: "calm".to_string(), place: place() }),
            r#"Move { mood: "calm", place: Some(Place { name: hidden, height: 3 }) }"#
        );
        assert_eq!(format!("{:?}", Count { total: 7, place: place() }), "Count { total: 7, place: Some(Place { name: hidden, height: 3 }) }");

        let measures = Measures { total: 7, r#type: "Ada".to_string(), ..Default::default() };
        assert!(format!("{measures:?}").ends_with("total: 7, type: hidden, place: None }"), "{measures:?}");
        assert_eq!(format!("{:?}", Hello { secret: "Ada".to_string() }), "Hello { secret: hidden }");
    }
}
`

func TestAMessageOfTheServerHidesPersonalDataAndSecrets(t *testing.T) {
	root := programtest.Copy(t, program)
	programtest.Set(t, root, "controllers.yaml", "types Place name", "type: string\npersonalData: true")
	programtest.Set(t, root, "controllers.yaml", "types Measures label", "type: string\npersonalData: true")
	programtest.Set(t, root, "controllers.yaml", "types Entry secret", "type: string\nx-secret: true")
	programtest.Build(t, root)

	target := t.TempDir()
	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")

	const driver = "src/driver/udp/mod.rs"

	programtest.Write(t, root, driver, programtest.Read(t, root, driver)+shownMessages)
	programtest.MustCargo(t, root, target, "test", "--lib", "shown")
}
