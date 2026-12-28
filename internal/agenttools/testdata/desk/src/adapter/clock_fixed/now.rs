use super::ClockFixed;
use crate::port::failure::Cause;

pub fn now(adapter: &ClockFixed) -> Result<String, Cause> {
    Ok(adapter.time.clone())
}
