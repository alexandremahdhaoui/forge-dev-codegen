use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;
use crate::types::place::Place;

pub fn places(adapter: &NotebookMemory) -> Result<Vec<Place>, Cause> {
    Ok(page(adapter)?.places.clone())
}
