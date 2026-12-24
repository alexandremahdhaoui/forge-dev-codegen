use crate::controller::{ControllerError, MeetingController, MeetingControllerImpl};
use crate::types::measures::Measures;
use crate::types::meeting::Meeting;
use crate::types::person::Person;

impl MeetingController for MeetingControllerImpl {
    fn close(&self) -> Result<Meeting, ControllerError> {
        Err(ControllerError::caller_is_unknown("nobody"))
    }

    fn list(&self) -> Result<Vec<Person>, ControllerError> {
        Ok(vec![])
    }

    fn measure(&self, input: Measures) -> Result<Measures, ControllerError> {
        Ok(input)
    }

    fn open(&self, input: Meeting) -> Result<Meeting, ControllerError> {
        Ok(input)
    }
}
