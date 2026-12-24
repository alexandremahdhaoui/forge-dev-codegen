use super::{DirectoryFactsLinux, DirectoryFactsLinuxConfig};
use crate::port::failure::Cause;

pub fn open(config: DirectoryFactsLinuxConfig) -> Result<DirectoryFactsLinux, Cause> {
    Ok(DirectoryFactsLinux { root: config.root.into() })
}
