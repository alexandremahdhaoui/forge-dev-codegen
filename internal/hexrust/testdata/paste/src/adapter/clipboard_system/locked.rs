use std::sync::MutexGuard;

use super::ClipboardSystem;
use crate::port::failure::Cause;

pub fn locked(adapter: &ClipboardSystem) -> Result<MutexGuard<'_, arboard::Clipboard>, Cause> {
    adapter.clipboard.lock().map_err(|error| Cause::of("locking the clipboard", error))
}
