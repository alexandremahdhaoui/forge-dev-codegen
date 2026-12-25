use super::{VaultRemote, VaultRemoteConfig};
use crate::port::failure::Cause;

pub fn open(config: VaultRemoteConfig) -> Result<VaultRemote, Cause> {
    if config.token.starts_with("expired") {
        return Err(Cause::new(format!("the token {} is expired", config.token)));
    }

    Ok(VaultRemote { token: config.token })
}
