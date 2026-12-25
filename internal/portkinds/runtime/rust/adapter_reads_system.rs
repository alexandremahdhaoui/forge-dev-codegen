{{ .Header }}

{{ range .Command.ReadModules -}}
use {{ $.CratePath }}adapter::{{ . }};
{{ end -}}
use {{ .CratePath }}port::{{ .Command.Module }}_reads::{{ .Command.Name }}Reads;
use {{ .CratePath }}port::failure::ReadError;
use {{ .CratePath }}types::{{ .Command.Module }}_ports::{{ .Command.Name }}Settings;
{{- if .Command.ReadImports }}
use {{ .CratePath }}types::run::{{ .Command.ReadImports }};
{{- end }}

pub struct {{ .Command.Name }}ReadsSystem {
    settings: {{ .Command.Name }}Settings,
}

impl {{ .Command.Name }}ReadsSystem {
    pub fn new(settings: {{ .Command.Name }}Settings) -> Self {
        Self { settings }
    }
}

impl {{ .Command.Name }}Reads for {{ .Command.Name }}ReadsSystem {
{{- range $i, $read := .Command.Reads }}
{{- if $i }}
{{ end }}
    fn {{ .Function }}(&self{{ if .Takes }}, request: {{ .Kind }}{{ end }}) -> Result<{{ .Answers }}, ReadError> {
        {{ .Module }}::read({{ range $j, $setting := .Settings }}{{ if $j }}, {{ end }}&self.settings.{{ $setting.Parameter }}{{ end }}{{ if .Schema }}, {{ quote .Schema }}{{ end }}{{ if .Takes }}, &request{{ end }}).map_err(|source| ReadError {
            function: "{{ .Function }}".to_string(),
            source,
        })
    }
{{- end }}
}
