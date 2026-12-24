use crate::controller::{ControllerError, PlaceController, PlaceControllerImpl};
use crate::types::counted::Counted;
use crate::types::place::Place;

impl PlaceController for PlaceControllerImpl {
    fn count(&self, input: Place) -> Result<Counted, ControllerError> {
        let entries = self.directory_facts.entry_count(&input.path)?;

        Ok(Counted {
            entries: i64::try_from(entries).unwrap_or(i64::MAX),
            path: self.directory_facts.canonical(&input.path)?,
        })
    }
}
