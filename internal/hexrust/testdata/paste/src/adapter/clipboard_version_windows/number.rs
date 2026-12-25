use windows_sys::Win32::System::DataExchange::GetClipboardSequenceNumber;

use super::ClipboardVersionWindows;
use crate::port::failure::Cause;

pub fn number(_adapter: &ClipboardVersionWindows) -> Result<i64, Cause> {
    match unsafe { GetClipboardSequenceNumber() } {
        0 => Err(Cause::new("reading the version of the clipboard without the right to read it")),
        number => Ok(number.into()),
    }
}
