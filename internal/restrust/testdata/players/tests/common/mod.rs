use std::time::{Instant, SystemTime};

use players::controller::{ControllerError, ObservabilityController};
use players::types::observability::{ActiveRequest, Call, Message, Request, SessionsChanged};

pub struct NothingRecorded;

impl ObservabilityController for NothingRecorded {
    fn begin(&self, _: &ActiveRequest) -> Result<(), ControllerError> {
        Ok(())
    }

    fn end(&self, _: &ActiveRequest) -> Result<(), ControllerError> {
        Ok(())
    }

    fn record(&self, _: &Request) -> Result<(), ControllerError> {
        Ok(())
    }

    fn record_call(&self, _: &Call) -> Result<(), ControllerError> {
        Ok(())
    }

    fn record_message(&self, _: &Message) -> Result<(), ControllerError> {
        Ok(())
    }

    fn count_sessions(&self, _: &SessionsChanged) -> Result<(), ControllerError> {
        Ok(())
    }
}

pub fn random_number() -> u64 {
    1
}

pub fn now() -> (SystemTime, Instant) {
    (SystemTime::now(), Instant::now())
}
