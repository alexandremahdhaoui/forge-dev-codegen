use super::{ClockSystem, ClockSystemConfig};
use crate::port::failure::Cause;

pub fn open(_: ClockSystemConfig) -> Result<ClockSystem, Cause> {
    Ok(ClockSystem)
}
