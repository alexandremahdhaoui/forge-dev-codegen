use std::collections::BTreeMap;

use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;

pub fn labels(adapter: &NotebookMemory) -> Result<BTreeMap<String, String>, Cause> {
    Ok(page(adapter)?.labels.clone())
}
