use crate::controller::{ControllerError, SessionController, SessionControllerImpl};
use crate::types::entry::Entry;
use crate::types::welcome::Welcome;

impl SessionController for SessionControllerImpl {
    fn open(&self, input: Entry) -> Result<Welcome, ControllerError> {
        if input.secret != "open" {
            return Err(ControllerError::secret_is_wrong());
        }

        Ok(Welcome {
            greeting: format!("welcome {}", String::from_utf8_lossy(&input.session_id)),
        })
    }
}
