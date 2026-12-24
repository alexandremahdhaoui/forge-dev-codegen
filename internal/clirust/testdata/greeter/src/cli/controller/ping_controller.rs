use crate::cli::controller::command_error::CommandError;
use crate::cli::controller::ping_impl::PingControllerImpl;
use crate::cli::controller::ping_port::PingController;
use crate::cli::types::input::PingInput;

impl PingController for PingControllerImpl {
    fn run(&self, input: &PingInput) -> Result<String, CommandError> {
        Ok(if input.loud { "PONG" } else { "pong" }.to_string())
    }
}
