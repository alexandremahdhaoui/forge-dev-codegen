use crate::controller::{ControllerError, ForgeController, ForgeControllerImpl};
use crate::types::document::Document;
use crate::types::finding::Finding;

impl ForgeController for ForgeControllerImpl {
    fn lint(&self, input: Document) -> Result<Vec<Finding>, ControllerError> {
        let directory = input.path.rsplit_once('/').map_or(".", |(directory, _)| directory);
        let answer = self.forge_program.lint(directory, &input.path, &input.text)?;

        Ok(answer.findings)
    }
}
