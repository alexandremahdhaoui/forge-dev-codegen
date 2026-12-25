use super::locked::locked;
use super::ClipboardSystem;
use crate::port::failure::Cause;

pub fn write(adapter: &ClipboardSystem, text: &str) -> Result<(), Cause> {
    locked(adapter)?.set_text(text).map_err(|error| Cause::of("writing the clipboard", error))
}
