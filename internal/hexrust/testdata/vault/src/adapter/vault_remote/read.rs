use super::VaultRemote;
use crate::port::failure::Cause;

pub fn read(adapter: &VaultRemote, name: &str) -> Result<String, Cause> {
    let token = &adapter.token;

    if name == "crash" {
        panic!("the vault crashed with the token {token}");
    }

    if name.contains("copied") {
        return Ok(format!("the entry holds the token {token}"));
    }

    let end = token.lines().last().unwrap_or_default();

    Err(Cause::new(format!("the vault refused {name} for the token {token}, which ends with {end} and reads as {token:?}")))
}
