use crate::controller::{ControllerError, PasteController, PasteControllerImpl};
use crate::types::held::Held;
use crate::types::typed::Typed;
use crate::util::line_ends::with_unix_line_ends;

impl PasteController for PasteControllerImpl {
    fn holds(&self, input: Typed) -> Result<Held, ControllerError> {
        Ok(Held {
            is_held: self.clipboard.read()? == Some(with_unix_line_ends(&input.text)),
            version: i64::from(self.clipboard_version.number()?),
        })
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;

    use super::*;
    use crate::controller::PasteControllerPorts;
    use crate::port::clipboard::MockClipboard;
    use crate::port::clipboard_version::MockClipboardVersion;

    #[test]
    fn an_empty_clipboard_holds_no_typed_text() {
        let mut clipboard = MockClipboard::new();
        clipboard.expect_read().returning(|| Ok(None));

        let mut clipboard_version = MockClipboardVersion::new();
        clipboard_version.expect_number().returning(|| Ok(4));

        let controller = PasteControllerImpl::new(PasteControllerPorts {
            clipboard: Arc::new(clipboard),
            clipboard_version: Arc::new(clipboard_version),
        });

        let held = controller.holds(Typed { text: "typed".to_string() }).unwrap();

        assert_eq!(held, Held { is_held: false, version: 4 });
    }
}
