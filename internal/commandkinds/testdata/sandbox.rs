use std::path::PathBuf;
use std::process::Command;

pub struct Sandbox {
    root: tempfile::TempDir,
}

impl Sandbox {
    pub fn new() -> Self {
        Self {
            root: tempfile::tempdir().expect("creating a sandbox"),
        }
    }

    pub fn path(&self, name: &str) -> PathBuf {
        self.root.path().join(name)
    }

    pub fn text(&self, text: &str) -> String {
        text.replace("SANDBOX", &self.root.path().display().to_string())
    }

    pub fn run(&self, line: &str) -> String {
        let output = Command::new("sh")
            .args(["-ec", line])
            .current_dir(self.root.path())
            .output()
            .expect("starting a shell");
        let said = String::from_utf8_lossy(&output.stderr);
        assert!(output.status.success(), "{line} ended with {}: {said}", output.status);
        String::from_utf8_lossy(&output.stdout).trim_end().to_string()
    }

    pub fn hidden(&self, text: &str) -> String {
        let text = text.replace(&self.root.path().display().to_string(), "SANDBOX");
        let mut hidden = String::new();
        let mut rest = text.as_str();
        while let Some(next) = rest.chars().next() {
            if let Some(key) = rest.strip_prefix("SHA256:") {
                hidden.push_str("KEY");
                rest = &key[43..];
                continue;
            }
            let word = rest.split(|letter: char| !letter.is_ascii_hexdigit()).next().unwrap_or_default();
            if word.len() == 40 {
                hidden.push_str("HASH");
                rest = &rest[40..];
            } else {
                let end = word.len().max(next.len_utf8());
                hidden.push_str(&rest[..end]);
                rest = &rest[end..];
            }
        }
        hidden
    }

    pub fn shown(&self, action: &str, target: &str, before: Option<Vec<u8>>, after: Option<Vec<u8>>) -> String {
        if before.is_none() && after.is_none() {
            return self.hidden(&format!("{action} {target}"));
        }
        let side = |content: Option<Vec<u8>>| content.map_or("nothing".to_string(), read);
        self.hidden(&format!("{action} {target}: {} becomes {}", side(before), side(after)))
    }

    pub fn shown_mode(&self, before: Option<u32>, after: Option<u32>) -> String {
        match (before, after) {
            (Some(before), Some(after)) if before != after => format!(", mode {before:04o} becomes {after:04o}"),
            _ => String::new(),
        }
    }

    pub fn chain(&self, error: &dyn std::error::Error) -> String {
        let mut text = error.to_string();
        let mut next = error.source();
        while let Some(source) = next {
            text += &format!(": {source}");
            next = source.source();
        }
        self.hidden(&text)
    }
}

pub fn read(content: Vec<u8>) -> String {
    String::from_utf8(content).expect("reading a text")
}
