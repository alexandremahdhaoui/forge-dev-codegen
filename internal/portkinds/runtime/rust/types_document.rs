{{ .Header }}

{{ with .Schema -}}
{{ if .Choices -}}
#[allow(clippy::large_enum_variant)]
#[derive(Debug, Clone, PartialEq)]
pub enum {{ .Name }} {
{{- range .Choices }}
    {{ .Variant }}({{ .Rust }}),
{{- end }}
}
{{ else -}}
#[derive(Debug, Clone, PartialEq)]
pub struct {{ .Name }} {
{{- range .Fields }}
    pub {{ .Ident }}: {{ .Rust }},
{{- end }}
}
{{ end -}}
{{ end -}}
