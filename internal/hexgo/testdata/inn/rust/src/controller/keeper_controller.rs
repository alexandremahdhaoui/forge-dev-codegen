use crate::controller::{ControllerError, KeeperControllerImpl, KeeperMethods, KeeperPorts};
use crate::types::room::Room;

impl KeeperMethods for KeeperControllerImpl {
    fn open(&self, ports: &KeeperPorts, input: Room) -> Result<(), ControllerError> {
        Ok(ports.room_store.put(input)?)
    }
}
