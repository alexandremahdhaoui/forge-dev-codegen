use crate::controller::{ControllerError, WeatherController, WeatherControllerImpl};
use crate::types::temperature::Temperature;

impl WeatherController for WeatherControllerImpl {
    fn read(&self) -> Result<Temperature, ControllerError> {
        let _ = self.dice.roll();

        Ok(self.thermometer.read("harbour")?)
    }
}
