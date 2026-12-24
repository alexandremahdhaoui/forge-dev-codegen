use crate::controller::{ControllerError, VersionController, VersionControllerImpl};
use crate::types::number::Number;

impl VersionController for VersionControllerImpl {
    fn show(&self) -> Result<Number, ControllerError> {
        Ok(Number { value: i64::from(self.clipboard_version.number()?) })
    }
}
