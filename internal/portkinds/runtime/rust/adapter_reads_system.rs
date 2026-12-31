{{ .Header }}

{{ if .Command.Requests -}}
use std::sync::{Mutex, PoisonError};

{{ end -}}
{{ range .Command.ReadModules -}}
use {{ $.CratePath }}adapter::{{ . }};
{{ end -}}
use {{ .CratePath }}port::{{ .Command.Module }}_reads::{{ .Command.Name }}Reads;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::{{ .Command.Module }}_ports::{{ .Command.Name }}Settings;
{{- if .Command.ReadImports }}
use {{ .CratePath }}types::run::{{ .Command.ReadImports }};
{{- end }}
{{- if .Command.Requests }}

type Kept<Request, Answer> = Mutex<Vec<(Request, Result<Answer, Cause>)>>;
{{- end }}

pub struct {{ .Command.Name }}ReadsSystem {
    settings: {{ .Command.Name }}Settings,
{{- range .Command.Requests }}
    {{ .Function }}: Option<Kept<{{ .Kind }}, {{ .Answers }}>>,
{{- end }}
}

impl {{ .Command.Name }}ReadsSystem {
    pub fn new(settings: {{ .Command.Name }}Settings) -> Self {
{{- if .Command.Requests }}
        Self {
            settings,
{{- range .Command.Requests }}
            {{ .Function }}: None,
{{- end }}
        }
{{- else }}
        Self { settings }
{{- end }}
    }
{{- if .Command.Requests }}

    pub fn that_answers_each_request_once(self) -> Self {
        Self {
{{- range .Command.Requests }}
            {{ .Function }}: Some(Kept::default()),
{{- end }}
            ..self
        }
    }
{{- end }}
}
{{- if .Command.Requests }}

fn read_or_reuse<Request: PartialEq, Answer: Clone>(
    kept: Option<&Kept<Request, Answer>>,
    request: Request,
    read: impl FnOnce(&Request) -> Result<Answer, Cause>,
) -> Result<Answer, Cause> {
    let Some(kept) = kept else {
        return read(&request);
    };
    let mut kept = kept.lock().unwrap_or_else(PoisonError::into_inner);
    if let Some((_, answer)) = kept.iter().find(|(earlier, _)| *earlier == request) {
        return answer.clone();
    }
    let answer = read(&request);
    kept.push((request, answer.clone()));
    answer
}
{{- end }}

impl {{ .Command.Name }}Reads for {{ .Command.Name }}ReadsSystem {
{{- range $i, $read := .Command.Reads }}
{{- if $i }}
{{ end }}
    fn {{ .Function }}(&self{{ if .Argument }}, {{ .Argument }}{{ end }}) -> Result<{{ .Answers }}, Cause> {
{{- if .OfFiles }}
        {{ .Module }}::read_files({{ quote .Schema }}, files)
{{- else if .Takes }}
        read_or_reuse(self.{{ .Function }}.as_ref(), request, |request| {
            {{ .Module }}::read({{ range .Settings }}&self.settings.{{ .Parameter }}, {{ end }}{{ if .Schema }}{{ quote .Schema }}, {{ end }}request)
        })
{{- else }}
        {{ .Module }}::read({{ range $j, $setting := .Settings }}{{ if $j }}, {{ end }}&self.settings.{{ $setting.Parameter }}{{ end }})
{{- end }}
    }
{{- end }}
}
