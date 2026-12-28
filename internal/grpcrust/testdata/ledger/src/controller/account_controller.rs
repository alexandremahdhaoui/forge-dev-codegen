use crate::controller::{AccountControllerImpl, AccountMethods, ControllerError};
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

impl AccountMethods for AccountControllerImpl {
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
            "ticketIsMissing" => ControllerError::ticket_is_missing(),
            "accountIsOfAnother" => ControllerError::account_is_of_another(),
            "accountIsUnknown" => ControllerError::account_is_unknown("one"),
            "reasonIsInvalid" => ControllerError::reason_is_invalid(),
            "accountIsClosed" => ControllerError::account_is_closed(),
            "callsAreTooMany" => ControllerError::calls_are_too_many(),
            _ => ControllerError::reason_is_missing(),
        })
    }
}
