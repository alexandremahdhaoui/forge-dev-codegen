use crate::rest::controller::{MemoController, MemoControllerError, MemoControllerImpl};
use crate::rest::types::memo::Memo;

impl MemoController for MemoControllerImpl {
    fn create_memo(&self, body: Memo) -> Result<Memo, MemoControllerError> {
        self.memo_store.put(body.clone())?;

        Ok(body)
    }
}
