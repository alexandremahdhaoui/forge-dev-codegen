use std::sync::Mutex;

use super::page::Page;

pub struct NotebookMemory {
    pub(super) word_limit: usize,
    pub(super) page: Mutex<Page>,
}
