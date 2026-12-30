use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Instant, SystemTime};

use ledger::controller::{AccountController, ControllerError, MeasureController, ObservabilityController};
use ledger::driver::grpc::{GrpcDriver, GrpcDriverConfig, GrpcDriverParts};
use ledger::types::observability::{ActiveRequest, Call, Message, Request, SessionsChanged};

static LAST_NUMBER: AtomicU64 = AtomicU64::new(1);

#[derive(Default)]
pub struct Recorded(pub Mutex<Vec<Call>>);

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

    fn record_call(&self, call: &Call) -> Result<(), ControllerError> {
        self.0.lock().unwrap().push(call.clone());

        Ok(())
    }

    fn record_message(&self, _: &Message) -> Result<(), ControllerError> {
        Ok(())
    }

    fn count_sessions(&self, _: &SessionsChanged) -> Result<(), ControllerError> {
        Ok(())
    }
}

pub fn driver(
    config: GrpcDriverConfig,
    accounts: Arc<dyn AccountController>,
    measures: Arc<dyn MeasureController>,
    recorded: Arc<Recorded>,
) -> GrpcDriver {
    GrpcDriver::new(GrpcDriverParts {
        config,
        random_number: || LAST_NUMBER.fetch_add(2, Ordering::Relaxed),
        now: || (SystemTime::now(), Instant::now()),
        account_controller: accounts,
        measure_controller: measures,
        observability_controller: recorded,
    })
}
