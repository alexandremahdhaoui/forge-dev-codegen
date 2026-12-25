use crate::controller::{ControllerError, SlipController, SlipControllerImpl};
use crate::port::google_verifier::GoogleVerifierError;
use crate::types::echo_slip::EchoSlip;
use crate::types::identity::Identity;
use crate::types::slip::Slip;
use crate::types::token::Token;

impl SlipController for SlipControllerImpl {
    fn check_token(&self, input: Token) -> Result<Identity, ControllerError> {
        self.google_verifier.verify(&input.token).map_err(|error| match error {
            GoogleVerifierError::Refused { reason, .. } => ControllerError::token_is_refused(reason),
            error => error.into(),
        })
    }

    fn echo(&self, input: EchoSlip) -> Result<Slip, ControllerError> {
        Ok(Slip {
            text: format!("{} {} {:?}", input.state, input.text, input.lang),
            pinned: input.pinned,
            mood: input.mood,
            count: input.count,
            tags: input.tags,
            place: input.place,
            remark: input.remark,
            nickname: input.nickname,
        })
    }
}
