use std::sync::Mutex;

use super::{ClipboardSystem, ClipboardSystemConfig};
use crate::port::failure::Cause;

pub fn open(_config: ClipboardSystemConfig) -> Result<ClipboardSystem, Cause> {
    let clipboard = arboard::Clipboard::new().map_err(|error| Cause::of("opening the clipboard", error))?;

    Ok(ClipboardSystem { clipboard: Mutex::new(clipboard) })
}
