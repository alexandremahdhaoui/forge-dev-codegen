use crate::controller::{ClerkControllerImpl, ClerkMethods, ClerkPorts, ControllerError};

impl ClerkMethods for ClerkControllerImpl {
    fn file(&self, _: &ClerkPorts) -> Result<(), ControllerError> {
        Ok(())
    }
}
