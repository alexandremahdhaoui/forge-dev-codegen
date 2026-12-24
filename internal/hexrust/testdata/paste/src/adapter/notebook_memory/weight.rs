use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;

pub fn weight(adapter: &NotebookMemory) -> Result<f64, Cause> {
    Ok(page(adapter)?.weight)
}
