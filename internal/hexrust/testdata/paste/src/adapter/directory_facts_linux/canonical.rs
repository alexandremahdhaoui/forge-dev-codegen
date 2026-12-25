use super::wanted_path::wanted_path;
use super::DirectoryFactsLinux;
use crate::port::failure::Cause;

pub fn canonical(adapter: &DirectoryFactsLinux, path: &str) -> Result<String, Cause> {
    let wanted = wanted_path(adapter, path);

    std::fs::canonicalize(&wanted)
        .map(|found| found.display().to_string())
        .map_err(|error| Cause::of(format!("resolving {}", wanted.display()), error))
}
