use crate::controller::{ControllerError, WeatherControllerImpl, WeatherMethods, WeatherPorts};
use crate::types::temperature::Temperature;

impl WeatherMethods for WeatherControllerImpl {
    fn read(&self, ports: &WeatherPorts) -> Result<Temperature, ControllerError> {
        let _ = ports.dice.roll();

        Ok(ports.thermometer.read("harbour")?)
    }
}
