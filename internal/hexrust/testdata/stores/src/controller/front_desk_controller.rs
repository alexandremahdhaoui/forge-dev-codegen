use crate::controller::{ControllerError, FrontDeskControllerImpl, FrontDeskMethods, FrontDeskPorts};
use crate::types::booking::Booking;
use crate::types::guest::Guest;
use crate::types::stay::Stay;

impl FrontDeskMethods for FrontDeskControllerImpl {
    fn book(&self, ports: &FrontDeskPorts, input: Booking) -> Result<Stay, ControllerError> {
        let stay = Stay {
            id: input.stay_id,
            guest_id: input.guest_id.clone(),
            room: input.room.clone(),
        };

        ports.guest_store.put(Guest {
            id: input.guest_id,
            name: input.guest_name,
        })?;
        ports.stay_store.put(stay.clone())?;

        if ports.stay_store.page_by_room(&input.room, None, None)?.len() > 1 {
            return Err(ControllerError::room_is_taken(&input.room));
        }

        Ok(stay)
    }
}
