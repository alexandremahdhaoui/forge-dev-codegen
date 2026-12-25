use crate::controller::{ControllerError, SessionControllerImpl, SessionMethods, SessionPorts};
use crate::port::entry_verifier::EntryVerifierError;
use crate::types::entry::Entry;
use crate::types::welcome::Welcome;

impl SessionMethods for SessionControllerImpl {
    fn open(&self, ports: &SessionPorts, input: Entry) -> Result<Welcome, ControllerError> {
        let guest = ports
            .entry_verifier
            .verify(&input.secret)
            .map_err(|error| match error {
                EntryVerifierError::Refused { .. } => ControllerError::secret_is_wrong(),
                broken => broken.into(),
            })?;

        Ok(Welcome {
            greeting: format!("{} {}", guest.greeting, String::from_utf8_lossy(&input.session_id)),
        })
    }
}
