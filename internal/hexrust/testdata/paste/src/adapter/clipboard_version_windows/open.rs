use super::{ClipboardVersionWindows, ClipboardVersionWindowsConfig};
use crate::port::failure::Cause;

pub fn open(_config: ClipboardVersionWindowsConfig) -> Result<ClipboardVersionWindows, Cause> {
    Ok(ClipboardVersionWindows {})
}
