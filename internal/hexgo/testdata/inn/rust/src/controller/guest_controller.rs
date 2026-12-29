use crate::controller::{ControllerError, GuestControllerImpl, GuestMethods, GuestPorts};
use crate::types::booking::Booking;
use crate::types::room::Room;
use crate::types::room_state::RoomState;
use crate::types::visit::Visit;

impl GuestMethods for GuestControllerImpl {
    fn meet(&self, ports: &GuestPorts, input: Visit) -> Result<Booking, ControllerError> {
        ports.door.meet(input.party)?;

        Ok(Booking {
            guest: input.guest,
            room: ports.door_name.get(),
        })
    }

    fn visit(&self, ports: &GuestPorts, input: Visit) -> Result<Booking, ControllerError> {
        let free = ports.room_store.page_by_state(RoomState::Free, None, None)?;
        let Some(room) = free.into_iter().next() else {
            return Err(ControllerError::inn_is_full(&input.guest));
        };

        ports.door.pause()?;
        ports.room_store.put(Room {
            id: room.id.clone(),
            guest: input.guest.clone(),
            state: RoomState::Taken,
        })?;

        assert_ne!(input.guest, "crash", "the guest falls down the stairs");

        Ok(Booking {
            guest: input.guest,
            room: room.id,
        })
    }
}
