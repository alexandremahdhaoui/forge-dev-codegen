{{ .Header }}

use std::io::ErrorKind;
use std::path::{Path, PathBuf};

use {{ .CratePath }}adapter::run_files::{self, Found, Place};
use {{ .CratePath }}adapter::run_names::quoted_path;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::NamedFile;

#[derive(Default)]
pub struct Listing {
    pub files: Vec<NamedFile>,
    pub failures: Vec<(PathBuf, Cause)>,
}

pub fn files_below(directory: &Path, path: &str) -> Result<Option<Listing>, Cause> {
    let root = Place::new(directory, path)?.path();
    let mut listing = Listing::default();
    let mut directories = vec![PathBuf::new()];
    while let Some(directory) = directories.pop() {
        let listed: PathBuf = root.iter().chain(directory.iter()).collect();
        let failed = |error: std::io::Error| Cause::of(format!("listing the directory {}", quoted_path(&listed)), error);
        let entries = match std::fs::read_dir(&listed).and_then(Iterator::collect::<std::io::Result<Vec<_>>>) {
            Ok(entries) => entries,
            Err(error) if error.kind() == ErrorKind::NotFound && listed == root => return Ok(None),
            Err(error) => {
                listing.failures.push((directory, failed(error)));
                continue;
            }
        };
        for entry in entries {
            let path = directory.join(entry.file_name());
            match entry.file_type().map_err(failed) {
                Ok(kind) if kind.is_dir() => directories.push(path),
                Ok(_) => match file_at(&root, &path) {
                    Ok(file) => listing.files.push(file),
                    Err(cause) => listing.failures.push((path, cause)),
                },
                Err(cause) => listing.failures.push((path, cause)),
            }
        }
    }
    listing.files.sort_by(|one, two| one.path.cmp(&two.path));
    listing.failures.sort_by(|(one, _), (two, _)| one.as_os_str().cmp(two.as_os_str()));
    Ok(Some(listing))
}

fn file_at(root: &Path, path: &Path) -> Result<NamedFile, Cause> {
    let place = Place::new(root, path)?;
    let name = path
        .to_str()
        .ok_or_else(|| Cause::new(format!("the name of {place} is not written in UTF-8, rename the file and start the command again")))?;
    match run_files::look(&place)? {
        Found::File { mode, content, .. } => Ok(NamedFile {
            path: name.to_string(),
            mode,
            content,
        }),
        Found::Nothing => Err(Cause::new(format!(
            "{place} disappeared while the command read the directory, start the command again"
        ))),
        Found::Other { kind, .. } => Err(run_files::in_the_way(&place, kind, "file")),
    }
}
