use crate::controller::{ControllerError, SlipControllerImpl, SlipMethods, SlipPorts};
use crate::types::echo_slip::EchoSlip;
use crate::types::place::Place;
use crate::types::places_messages::GetPlaceRequest;
use crate::types::slip::Slip;

impl SlipMethods for SlipControllerImpl {
    fn echo(&self, _: &SlipPorts, input: EchoSlip) -> Result<Slip, ControllerError> {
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

    fn find_place(&self, ports: &SlipPorts, input: Place) -> Result<Place, ControllerError> {
        let found = ports.places_client.get_place(GetPlaceRequest { name: input.name })?;

        Ok(Place { name: found.name })
    }
}
