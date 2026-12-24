{{ .Header }}

use std::path::Path;

use {{ .CratePath }}port::failure::Cause;

pub fn quoted(text: &str) -> String {
    let plain = |letter: char| letter.is_alphanumeric() || "/._-@%+=:".contains(letter);
    if !text.is_empty() && text.chars().all(plain) {
        return text.to_string();
    }
    format!("{text:?}")
}

pub fn quoted_path(path: &Path) -> String {
    path.to_str().map_or_else(|| format!("{path:?}"), quoted)
}

pub fn refuse_a_relative_path(path: &Path) -> Result<(), Cause> {
    if path.is_absolute() {
        return Ok(());
    }
    Err(Cause::new(format!("{} is not an absolute path", quoted_path(path))))
}

pub fn is_hidden(name: &str) -> bool {
    name.split('/').any(|part| {
        let run = part.rsplit_once(".{{ .Tool }}-").map_or("", |(_, run)| run);
        part.starts_with('.') && !run.is_empty() && run.bytes().all(|letter| letter.is_ascii_digit())
    })
}
