use crate::controller::{ControllerError, VaultController, VaultControllerImpl};
use crate::types::document::Document;
use crate::types::entry::Entry;
use crate::types::finding::Finding;

impl VaultController for VaultControllerImpl {
    fn lint(&self, input: Document) -> Result<Vec<Finding>, ControllerError> {
        let message = self.vault.read(&input.path)?;

        Ok(vec![Finding {
            path: input.path,
            line: 1,
            column: 1,
            end_column: 1,
            rule: "copied".to_string(),
            message,
        }])
    }

    fn show(&self, input: Entry) -> Result<Entry, ControllerError> {
        Ok(Entry { name: self.vault.read(&input.name)? })
    }
}
