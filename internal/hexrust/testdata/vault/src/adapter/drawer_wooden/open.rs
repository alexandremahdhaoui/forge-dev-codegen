use super::{DrawerWooden, DrawerWoodenConfig};
use crate::port::failure::Cause;

pub fn open(config: DrawerWoodenConfig) -> Result<DrawerWooden, Cause> {
    Ok(DrawerWooden { code: config.code })
}
