use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;

pub fn raw(adapter: &NotebookMemory) -> Result<Vec<u8>, Cause> {
    Ok(page(adapter)?.raw.clone())
}
