use super::{ClockFixed, ClockFixedConfig};
use crate::port::failure::Cause;

pub fn open(config: ClockFixedConfig) -> Result<ClockFixed, Cause> {
    Ok(ClockFixed { time: config.time })
}
