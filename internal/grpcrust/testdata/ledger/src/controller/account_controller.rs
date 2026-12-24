use crate::controller::{AccountController, AccountControllerImpl, ControllerError};
use crate::types::account::Account;
use crate::types::mood::Mood;
use crate::types::owner::Owner;
use crate::types::refusal::Refusal;

fn sample() -> Account {
    let owner = Owner {
        name: "Ada".to_string(),
        aliases: vec!["A".to_string()],
    };

    Account {
        account_id: "one".to_string(),
        owner: owner.clone(),
        deputy: None,
        heirs: vec![owner],
        mood: Mood::VeryLoud,
    }
}

impl AccountController for AccountControllerImpl {
    fn close_all(&self) -> Result<Account, ControllerError> {
        Ok(sample())
    }

    fn list(&self) -> Result<Vec<Account>, ControllerError> {
        Ok(vec![sample()])
    }

    fn open(&self, input: Account) -> Result<Account, ControllerError> {
        Ok(input)
    }

    fn refuse(&self, input: Refusal) -> Result<(), ControllerError> {
        Err(match input.reason.as_str() {
            "Authentication" => ControllerError::ticket_is_missing(),
            "Authorization" => ControllerError::account_is_of_another(),
            "NotFound" => ControllerError::account_is_unknown("one"),
            "Invalid" => ControllerError::reason_is_invalid(),
            "Semantic" => ControllerError::account_is_closed(),
            "RateLimited" => ControllerError::calls_are_too_many(),
            _ => ControllerError::reason_is_missing(),
        })
    }
}
