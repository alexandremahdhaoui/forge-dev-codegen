use crate::controller::{ControllerError, ForgeControllerImpl, ForgeMethods, ForgePorts};
use crate::port::forge_program::LintInput;
use crate::types::document::Document;
use crate::types::finding::Finding;

impl ForgeMethods for ForgeControllerImpl {
    fn lint(&self, ports: &ForgePorts, input: Document) -> Result<Vec<Finding>, ControllerError> {
        let directory = input.path.rsplit_once('/').map_or(".", |(directory, _)| directory).to_string();
        let answer = ports.forge_program.lint(LintInput { directory, path: input.path, text: input.text })?;

        Ok(answer.findings)
    }
}
