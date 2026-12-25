use crate::controller::{ControllerError, KeeperControllerImpl, KeeperMethods, KeeperPorts};

impl KeeperMethods for KeeperControllerImpl {
    fn rest(&self, _: &KeeperPorts) -> Result<(), ControllerError> {
        Ok(())
    }
}
