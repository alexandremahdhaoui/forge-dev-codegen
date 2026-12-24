use crate::controller::{ControllerError, KeeperController, KeeperControllerImpl};

impl KeeperController for KeeperControllerImpl {
    fn rest(&self) -> Result<(), ControllerError> {
        Ok(())
    }
}
