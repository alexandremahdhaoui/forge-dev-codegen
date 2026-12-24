use crate::controller::{ControllerError, RoomController, RoomControllerImpl};
use crate::types::room::Room;
use crate::types::seat::Seat;

impl RoomController for RoomControllerImpl {
    fn free_seats(&self, input: Room) -> Result<Vec<Seat>, ControllerError> {
        Ok((1..=input.free)
            .map(|number| Seat {
                is_free: true,
                light: input.light,
                number,
                room: input.room.clone(),
            })
            .collect())
    }
}
