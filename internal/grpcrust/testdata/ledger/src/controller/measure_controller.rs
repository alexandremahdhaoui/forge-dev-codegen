use crate::controller::{ControllerError, MeasureControllerImpl, MeasureMethods};
use crate::types::measures::Measures;

impl MeasureMethods for MeasureControllerImpl {
    fn measure(&self, input: Measures) -> Result<Measures, ControllerError> {
        Ok(input)
    }
}
