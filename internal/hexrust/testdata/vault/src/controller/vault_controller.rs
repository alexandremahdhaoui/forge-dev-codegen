use crate::controller::{ControllerError, VaultControllerImpl, VaultMethods, VaultPorts};
use crate::types::document::Document;
use crate::types::entry::Entry;
use crate::types::finding::Finding;

impl VaultMethods for VaultControllerImpl {
    fn lint(&self, ports: &VaultPorts, input: Document) -> Result<Vec<Finding>, ControllerError> {
        let message = ports.vault.read(&input.path)?;

        Ok(vec![Finding {
            path: input.path,
            line: 1,
            column: 1,
            end_column: 1,
            rule: "copied".to_string(),
            message,
        }])
    }

    fn show(&self, ports: &VaultPorts, input: Entry) -> Result<Entry, ControllerError> {
        Ok(Entry { name: ports.vault.read(&input.name)? })
    }
}
