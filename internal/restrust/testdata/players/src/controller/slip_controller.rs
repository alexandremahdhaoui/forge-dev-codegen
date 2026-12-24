use crate::controller::{ControllerError, SlipController, SlipControllerImpl};
use crate::types::echo_slip::EchoSlip;
use crate::types::place::Place;
use crate::types::places_messages::GetPlaceRequest;
use crate::types::slip::Slip;

impl SlipController for SlipControllerImpl {
    fn echo(&self, input: EchoSlip) -> Result<Slip, ControllerError> {
        Ok(Slip {
            text: input.text,
            pinned: input.pinned,
            mood: input.mood,
            count: input.count,
            tags: input.tags,
            place: input.place,
            remark: input.remark,
            nickname: input.nickname,
        })
    }

    fn find_place(&self, input: Place) -> Result<Place, ControllerError> {
        let found = self.places_client.get_place(GetPlaceRequest { name: input.name })?;

        Ok(Place { name: found.name })
    }
}
