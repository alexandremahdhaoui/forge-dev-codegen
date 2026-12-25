use super::locked::locked;
use super::ClipboardSystem;
use crate::port::failure::Cause;
use crate::util::line_ends::with_unix_line_ends;

pub fn read(adapter: &ClipboardSystem) -> Result<Option<String>, Cause> {
    match locked(adapter)?.get_text() {
        Ok(text) => Ok(Some(with_unix_line_ends(&text))),
        Err(arboard::Error::ContentNotAvailable) => Ok(None),
        Err(error) => Err(Cause::of("reading the clipboard", error)),
    }
}
