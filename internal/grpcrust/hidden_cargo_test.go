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

package grpcrust_test

import (
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const shownMessages = `
#[cfg(test)]
mod shown {
    use super::pb::{Measures, OpenRequest, Owner, RefuseRequest};

    #[test]
    fn a_message_hides_the_fields_that_the_type_of_the_controller_hides() {
        let owner = Owner { name: "Ada".to_string(), aliases: vec!["Countess".to_string()] };
        let request = OpenRequest { account_id: "a-1".to_string(), owner: Some(owner), mood: "calm".to_string(), ..Default::default() };
        assert_eq!(
            format!("{request:?}"),
            r#"OpenRequest { account_id: "a-1", owner: Some(Owner { name: hidden, aliases: ["Countess"] }), deputy: None, heirs: [], mood: "calm" }"#
        );

        let measures = Measures { total: 7, r#type: "Ada".to_string(), ..Default::default() };
        assert!(format!("{measures:?}").ends_with("total: 7, type: hidden }"), "{measures:?}");
        assert_eq!(format!("{:?}", RefuseRequest { reason: "Ada".to_string() }), "RefuseRequest { reason: hidden }");
    }
}
`

func TestAMessageOfTheServerHidesPersonalDataAndSecrets(t *testing.T) {
	root := programtest.Copy(t, program)
	programtest.Set(t, root, callsFile, "types Owner name", "type: string\npersonalData: true")
	programtest.Set(t, root, callsFile, "types Measures label", "type: string\npersonalData: true")
	programtest.Set(t, root, callsFile, "types Refusal reason", "type: string\nx-secret: true")
	programtest.Build(t, root)

	target := t.TempDir()
	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")

	const driver = "src/driver/grpc/mod.rs"

	programtest.Write(t, root, driver, programtest.Read(t, root, driver)+shownMessages)
	programtest.MustCargo(t, root, target, "test", "--lib", "shown")
}
