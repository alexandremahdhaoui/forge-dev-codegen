use crate::controller::{ControllerError, VersionControllerImpl, VersionMethods, VersionPorts};
use crate::types::number::Number;

impl VersionMethods for VersionControllerImpl {
    fn show(&self, ports: &VersionPorts) -> Result<Number, ControllerError> {
        Ok(Number { value: ports.clipboard_version.number()? })
    }
}
