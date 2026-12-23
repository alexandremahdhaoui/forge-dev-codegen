{{ .Header }}

use {{ .CratePath }}port::failure::ReadError;
{{- if .Command.ReadImports }}
use {{ .CratePath }}types::run::{{ .Command.ReadImports }};
{{- end }}

#[cfg_attr(test, mockall::automock)]
pub trait {{ .Command.Name }}Reads: Send + Sync {
{{- range .Command.Reads }}
    fn {{ .Function }}(&self{{ if .Takes }}, request: {{ .Kind }}{{ end }}) -> Result<{{ .Answers }}, ReadError>;
{{- end }}
}
