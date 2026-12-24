use std::path::PathBuf;

use super::DirectoryFactsLinux;

pub fn wanted_path(adapter: &DirectoryFactsLinux, path: &str) -> PathBuf {
    adapter.root.join(path)
}
