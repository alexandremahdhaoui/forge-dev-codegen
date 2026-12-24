use crate::cli::controller::command_error::CommandError;
use crate::cli::controller::greet_impl::GreetControllerImpl;
use crate::cli::controller::greet_port::GreetController;
use crate::cli::types::input::GreetInput;

impl GreetController for GreetControllerImpl {
    fn run(&self, input: &GreetInput) -> Result<String, CommandError> {
        if input.name.is_empty() {
            return Err(CommandError::refused(format!("the guest with the token {:?} has no name", input.token)));
        }

        Ok(format!(
            "{} {:?}\n{}\n{}\n{:?}\n",
            input.token,
            input.token,
            input.codes.join(" "),
            input.pin,
            input.labels
        ))
    }
}
