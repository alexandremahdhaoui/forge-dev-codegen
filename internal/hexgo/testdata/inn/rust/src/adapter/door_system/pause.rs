use std::time::Duration;

use super::DoorSystem;
use crate::port::failure::Cause;

pub fn pause(_: &DoorSystem) -> Result<(), Cause> {
    std::thread::sleep(Duration::from_millis(1));

    Ok(())
}
