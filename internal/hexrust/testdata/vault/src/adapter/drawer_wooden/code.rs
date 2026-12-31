use super::DrawerWooden;
use crate::port::failure::Cause;

pub fn code(adapter: &DrawerWooden) -> Result<String, Cause> {
    Ok(adapter.code.clone())
}
