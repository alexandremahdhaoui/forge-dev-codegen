use crate::controller::{ControllerError, MeasureController, MeasureControllerImpl};
use crate::types::measures::Measures;

impl MeasureController for MeasureControllerImpl {
    fn measure(&self, input: Measures) -> Result<Measures, ControllerError> {
        Ok(input)
    }
}
