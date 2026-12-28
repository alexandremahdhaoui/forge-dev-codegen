use super::ClockSystem;
use crate::port::failure::Cause;

pub fn now(_: &ClockSystem) -> Result<String, Cause> {
    Err(Cause::new("the clock of the system is no part of this test"))
}
