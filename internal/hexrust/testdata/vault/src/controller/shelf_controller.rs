use crate::controller::{ControllerError, ShelfControllerImpl, ShelfMethods, ShelfPorts};
use crate::types::entry::Entry;

impl ShelfMethods for ShelfControllerImpl {
    fn open(&self, ports: &ShelfPorts, input: Entry) -> Result<Entry, ControllerError> {
        ports.drawer.code()?;

        Ok(input)
    }
}
