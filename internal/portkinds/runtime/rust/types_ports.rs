{{ .Header }}

use std::path::PathBuf;
{{ if .Command.Changes }}
use {{ .CratePath }}types::run::{{ .Command.ChangeImports }};
{{ end }}
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct {{ .Command.Name }}Settings {
{{- range .Command.Settings }}
    pub {{ . }}: PathBuf,
{{- end }}
}
{{ if .Command.Changes }}
#[derive(Debug)]
pub struct {{ .Command.Name }}Changes {
    settings: {{ .Command.Name }}Settings,
    changes: Vec<Change>,
}

impl {{ .Command.Name }}Changes {
    pub fn new(settings: &{{ .Command.Name }}Settings) -> Self {
        Self {
            settings: settings.clone(),
            changes: Vec::new(),
        }
    }

    pub fn into_list(self) -> Vec<Change> {
        self.changes
    }

    pub fn announce(&mut self, text: impl Into<String>) {
        self.changes.push(Change::Announcement(text.into()));
    }

    pub fn fail_after(&mut self, text: impl Into<String>) {
        self.changes.push(Change::FailAfter(text.into()));
    }
{{- if .Command.ReplacesEditedFiles }}

    pub fn force(&mut self, is_forced: bool) {
        self.changes.push(Change::Force(is_forced));
    }

    pub fn leave_files_of(&mut self, owner: impl Into<String>, hint: impl Into<String>) {
        self.changes.push(Change::LeaveFilesOf {
            owner: owner.into(),
            hint: hint.into(),
        });
    }
{{- end }}
{{- range .Command.Changes }}

    pub fn {{ .Function }}(&mut self, request: {{ .Kind }}) {
        let change = {{ .Kind }}Change {
{{- range .Settings }}
            {{ .Name }}: self.settings.{{ .Parameter }}.clone(),
{{- end }}
            request,
        };
        self.changes.push(Change::{{ .Kind }}(change));
    }
{{- end }}
}
{{ end -}}
