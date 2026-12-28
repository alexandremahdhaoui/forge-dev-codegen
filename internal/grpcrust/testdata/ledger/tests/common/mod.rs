use std::sync::Arc;
use std::time::{Instant, SystemTime};

use ledger::controller::{AccountController, ControllerError, MeasureController, ObservabilityController};
use ledger::driver::grpc::{GrpcDriver, GrpcDriverConfig};
use ledger::types::observability::{ActiveRequest, Call, Request};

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
}

pub fn driver(config: GrpcDriverConfig, accounts: Arc<dyn AccountController>, measures: Arc<dyn MeasureController>) -> GrpcDriver {
    GrpcDriver::new(config, || 1, || (SystemTime::now(), Instant::now()), accounts, measures, Arc::new(NothingRecorded))
}
