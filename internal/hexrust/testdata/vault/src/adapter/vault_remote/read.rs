use super::VaultRemote;
use crate::port::failure::Cause;

pub fn read(adapter: &VaultRemote, name: &str) -> Result<String, Cause> {
    let token = &adapter.token;

    if name.contains("copied") {
        return Ok(format!("the entry holds the token {token}"));
    }

    Err(Cause::new(format!("the vault refused {name} for the token {token}, which it reads as {token:?}")))
}
