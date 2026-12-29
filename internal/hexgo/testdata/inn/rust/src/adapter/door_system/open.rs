use super::{DoorSystem, DoorSystemConfig};
use crate::port::failure::Cause;

pub fn open(_: DoorSystemConfig) -> Result<DoorSystem, Cause> {
    Ok(DoorSystem::default())
}
