use super::{VaultRemote, VaultRemoteConfig};
use crate::port::failure::Cause;

pub fn open(config: VaultRemoteConfig) -> Result<VaultRemote, Cause> {
    let token = config.token.trim().to_string();

    if token.starts_with("expired") {
        return Err(Cause::new(format!("the token {token} is expired")));
    }

    Ok(VaultRemote { token })
}
