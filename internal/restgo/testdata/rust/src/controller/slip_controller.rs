use crate::controller::{ControllerError, SlipControllerImpl, SlipMethods, SlipPorts};
use crate::port::google_verifier::GoogleVerifierError;
use crate::types::echo_slip::EchoSlip;
use crate::types::identity::Identity;
use crate::types::place::Place;
use crate::types::places_messages::GetPlaceRequest;
use crate::types::slip::Slip;
use crate::types::token::Token;

impl SlipMethods for SlipControllerImpl {
    fn check_token(&self, ports: &SlipPorts, input: Token) -> Result<Identity, ControllerError> {
        ports.google_verifier.verify(&input.token).map_err(|error| match error {
            GoogleVerifierError::Refused { reason, .. } => ControllerError::token_is_refused(reason),
            error => error.into(),
        })
    }

    fn echo(&self, _: &SlipPorts, input: EchoSlip) -> Result<Slip, ControllerError> {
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

    fn find_place(&self, ports: &SlipPorts, input: Place) -> Result<Place, ControllerError> {
        let found = ports.places_client.get_place(GetPlaceRequest { name: input.name })?;

        Ok(Place { name: found.name })
    }
}
