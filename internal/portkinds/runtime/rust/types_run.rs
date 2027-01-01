{{ .Header }}
{{ if .Imports }}
{{ range .Imports -}}
use {{ . }};
{{ end -}}
{{ end -}}
{{ range .Types }}
{{ . -}}
{{ end -}}
{{ range .Kinds -}}
{{ if .Takes }}
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct {{ .Name }} {
{{- range .Takes }}
    pub {{ .Name }}: {{ .Type }},
{{- end }}
}
{{ end -}}
{{ if .Undo }}
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct {{ .Name }}Change {
{{- range .Settings }}
    pub {{ . }}: PathBuf,
{{- end }}
    pub request: {{ .Name }},
}
{{ end -}}
{{ end -}}
{{ if .Changes }}
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Change {
    Announcement(String),
    FailAfter(String),
{{- if .ReplacesEditedFiles }}
    Force(bool),
    LeaveFilesOf {
        owner: String,
        hint: String,
    },
{{- end }}
{{- range .Changes }}
    {{ . }}({{ . }}Change),
{{- end }}
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ShownChange {
    pub action: String,
    pub target: String,
    pub before: Option<Vec<u8>>,
    pub after: Option<Vec<u8>>,
    pub from_history: bool,
    pub mode_before: Option<u32>,
    pub mode_after: Option<u32>,
}

impl ShownChange {
    pub fn announcement(text: impl Into<String>) -> Self {
        Self::without_content(text, String::new())
    }

    pub fn is_announcement(&self) -> bool {
        self.target.is_empty()
    }

    pub fn without_content(action: impl Into<String>, target: impl Into<String>) -> Self {
        Self {
            action: action.into(),
            target: target.into(),
            before: None,
            after: None,
            from_history: false,
            mode_before: None,
            mode_after: None,
        }
    }
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct RunReport {
    pub taken_back: usize,
    pub finished: usize,
    pub kept: Vec<String>,
}

impl RunReport {
    pub fn is_empty(&self) -> bool {
        self == &Self::default()
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Review {
    pub text: String,
    pub changes: Vec<ShownChange>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Applied {
    Done { text: String, has_problems: bool },
    ListIsNew(Review),
}
{{ end -}}
