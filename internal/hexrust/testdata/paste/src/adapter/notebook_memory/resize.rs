use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;

pub fn resize(adapter: &NotebookMemory, size: u32) -> Result<(), Cause> {
    page(adapter)?.size = size;

    Ok(())
}
