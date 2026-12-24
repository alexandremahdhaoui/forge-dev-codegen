use std::sync::Mutex;

pub struct ClipboardSystem {
    pub(super) clipboard: Mutex<arboard::Clipboard>,
}
