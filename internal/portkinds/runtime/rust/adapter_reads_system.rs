{{ .Header }}

{{ range .Command.ReadModules -}}
use {{ $.CratePath }}adapter::{{ . }};
{{ end -}}
use {{ .CratePath }}port::{{ .Command.Module }}_reads::{{ .Command.Name }}Reads;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::{{ .Command.Module }}_ports::{{ .Command.Name }}Settings;
{{- if .Command.ReadImports }}
use {{ .CratePath }}types::run::{{ .Command.ReadImports }};
{{- end }}

pub struct {{ .Command.Name }}ReadsSystem {
    settings: {{ .Command.Name }}Settings,
{{- range .Command.Documents }}
    {{ .Function }}: Option<{{ .Module }}::Kept<{{ .Answers }}>>,
{{- end }}
}

impl {{ .Command.Name }}ReadsSystem {
    pub fn new(settings: {{ .Command.Name }}Settings) -> Self {
{{- if .Command.Documents }}
        Self {
            settings,
{{- range .Command.Documents }}
            {{ .Function }}: None,
{{- end }}
        }
{{- else }}
        Self { settings }
{{- end }}
    }
{{- if .Command.Documents }}

    pub fn that_reads_documents_once(self) -> Self {
        Self {
{{- range .Command.Documents }}
            {{ .Function }}: Some({{ .Module }}::Kept::default()),
{{- end }}
            ..self
        }
    }
{{- end }}
}

impl {{ .Command.Name }}Reads for {{ .Command.Name }}ReadsSystem {
{{- range $i, $read := .Command.Reads }}
{{- if $i }}
{{ end }}
    fn {{ .Function }}(&self{{ if .Takes }}, request: {{ .Kind }}{{ end }}) -> Result<{{ .Answers }}, Cause> {
        {{ .Module }}::read{{ if .Schema }}_or_reuse{{ end }}({{ if .Schema }}self.{{ .Function }}.as_ref(), {{ end }}{{ range $j, $setting := .Settings }}{{ if $j }}, {{ end }}&self.settings.{{ $setting.Parameter }}{{ end }}{{ if .Schema }}, {{ quote .Schema }}{{ end }}{{ if .Takes }}, &request{{ end }})
    }
{{- end }}
}
