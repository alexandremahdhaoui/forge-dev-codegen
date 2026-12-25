use crate::controller::{ControllerError, PlaceControllerImpl, PlaceMethods, PlacePorts};
use crate::types::counted::Counted;
use crate::types::place::Place;

impl PlaceMethods for PlaceControllerImpl {
    fn count(&self, ports: &PlacePorts, input: Place) -> Result<Counted, ControllerError> {
        Ok(Counted {
            entries: ports.directory_facts.entry_count(&input.path)?,
            path: ports.directory_facts.canonical(&input.path)?,
        })
    }
}
