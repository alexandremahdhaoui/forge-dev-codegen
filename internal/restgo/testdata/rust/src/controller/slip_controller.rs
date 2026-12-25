use crate::controller::{ControllerError, SlipController, SlipControllerImpl};
use crate::types::echo_slip::EchoSlip;
use crate::types::slip::Slip;

impl SlipController for SlipControllerImpl {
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
