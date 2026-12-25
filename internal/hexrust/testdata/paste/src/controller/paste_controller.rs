use crate::controller::{ControllerError, PasteControllerImpl, PasteMethods, PastePorts};
use crate::types::held::Held;
use crate::types::typed::Typed;
use crate::util::line_ends::with_unix_line_ends;

impl PasteMethods for PasteControllerImpl {
    fn holds(&self, ports: &PastePorts, input: Typed) -> Result<Held, ControllerError> {
        Ok(Held {
            is_held: ports.clipboard.read()? == Some(with_unix_line_ends(&input.text)),
            version: ports.clipboard_version.number()?,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::port::clipboard::MockClipboard;
    use crate::port::clipboard_version::MockClipboardVersion;

    #[test]
    fn an_empty_clipboard_holds_no_typed_text() {
        let mut clipboard = MockClipboard::new();
        clipboard.expect_read().returning(|| Ok(None));

        let mut clipboard_version = MockClipboardVersion::new();
        clipboard_version.expect_number().returning(|| Ok(4));

        let ports = PastePorts {
            clipboard: &clipboard,
            clipboard_version: &clipboard_version,
        };

        let held = PasteControllerImpl.holds(&ports, Typed { text: "typed".to_string() }).unwrap();

        assert_eq!(held, Held { is_held: false, version: 4 });
    }
}
