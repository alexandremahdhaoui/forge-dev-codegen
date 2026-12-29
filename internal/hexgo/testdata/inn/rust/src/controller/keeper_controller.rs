use crate::controller::{ControllerError, KeeperControllerImpl, KeeperMethods, KeeperPorts};
use crate::types::room::Room;
use crate::types::room_state::RoomState;
use crate::types::run::ReadFile;

impl KeeperMethods for KeeperControllerImpl {
    fn open(&self, ports: &KeeperPorts, input: Room) -> Result<(), ControllerError> {
        let path = input.id.clone();
        let state = match ports.reads.read_file_in_inn_dir(ReadFile { path })? {
            Some(_) => RoomState::Taken,
            None => input.state,
        };

        Ok(ports.room_store.put(Room { state, ..input })?)
    }
}
