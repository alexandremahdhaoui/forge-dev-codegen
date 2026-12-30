use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Instant, SystemTime};

use arena::controller::{ControllerError, GameController, ObservabilityController, SessionController};
use arena::driver::udp::{UdpDriver, UdpDriverConfig, UdpDriverParts};
use arena::types::observability::{ActiveRequest, Call, Message, Request, SessionsChanged};

static LAST_NUMBER: AtomicU64 = AtomicU64::new(1);

#[derive(Default)]
pub struct Recorded {
    pub messages: Mutex<Vec<Message>>,
    pub sessions: Mutex<Vec<i32>>,
}

impl ObservabilityController for Recorded {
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

    fn record_message(&self, message: &Message) -> Result<(), ControllerError> {
        self.messages.lock().unwrap().push(message.clone());

        Ok(())
    }

    fn count_sessions(&self, changed: &SessionsChanged) -> Result<(), ControllerError> {
        self.sessions.lock().unwrap().push(changed.by);

        Ok(())
    }
}

pub fn driver(
    config: UdpDriverConfig,
    game: Arc<dyn GameController>,
    sessions: Arc<dyn SessionController>,
    recorded: Arc<Recorded>,
) -> UdpDriver {
    UdpDriver::new(UdpDriverParts {
        config,
        random_number: || LAST_NUMBER.fetch_add(2, Ordering::Relaxed),
        now: || (SystemTime::now(), Instant::now()),
        game_controller: game,
        session_controller: sessions,
        observability_controller: recorded,
    })
}
