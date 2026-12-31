use std::path::Path;
use std::time::Duration;

use super::VaultRemote;
use crate::port::failure::Cause;

fn wait_for_the_release(directory: &Path) -> Result<(), Cause> {
    std::fs::write(directory.join("started"), "").map_err(|error| Cause::new(format!("telling that the call has started: {error}")))?;

    while !directory.join("release").exists() {
        std::thread::sleep(Duration::from_millis(10));
    }

    Ok(())
}

pub fn read(adapter: &VaultRemote, name: &str) -> Result<String, Cause> {
    let token = &adapter.token;

    if name == "crash" {
        panic!("the vault crashed with the token {token}");
    }

    if let Some(directory) = name.strip_prefix("crash after ") {
        wait_for_the_release(Path::new(directory))?;

        panic!("the vault crashed with the token {token}");
    }

    if name.contains("copied") {
        return Ok(format!("the entry holds the token {token}"));
    }

    let end = token.lines().last().unwrap_or_default();

    Err(Cause::new(format!("the vault refused {name} for the token {token}, which ends with {end} and reads as {token:?}")))
}
