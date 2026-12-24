use crate::cli::controller::command_error::CommandError;
use crate::cli::controller::invite_impl::InviteControllerImpl;
use crate::cli::controller::invite_port::InviteController;
use crate::cli::types::input::InviteInput;

impl InviteController for InviteControllerImpl {
    fn run(&self, input: &InviteInput) -> Result<String, CommandError> {
        let answer = format!(
            "{} seats for {} and {:?}\n",
            input.pin, input.name, input.guests
        );

        Ok(if input.loud { answer.to_uppercase() } else { answer })
    }
}
