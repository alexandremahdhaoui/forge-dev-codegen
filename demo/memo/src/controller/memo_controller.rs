use crate::controller::{ControllerError, MemoController, MemoControllerImpl};
use crate::types::memo::Memo;

impl MemoController for MemoControllerImpl {
    fn create(&self, input: Memo) -> Result<Memo, ControllerError> {
        self.memo_store.put(input.clone())?;

        Ok(input)
    }
}
