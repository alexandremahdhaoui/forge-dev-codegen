use super::wanted_path::wanted_path;
use super::DirectoryFactsLinux;
use crate::port::failure::Cause;

pub fn entry_count(adapter: &DirectoryFactsLinux, path: &str) -> Result<i64, Cause> {
    let wanted = wanted_path(adapter, path);

    std::fs::read_dir(&wanted)
        .map(|entries| entries.count() as i64)
        .map_err(|error| Cause::of(format!("listing {}", wanted.display()), error))
}
