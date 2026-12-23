{{- define "setting" -}}
{{ .Header }}
{{ $p := .Port }}{{ $a := .Adapter }}{{ $value := .Spec.value }}
use {{ .CratePath }}port::{{ $p.Snake }}::{{ "{" }}{{ $p.Name }}, {{ $p.Error }}{{ "}" }};
use {{ .CratePath }}types::{{ $value.Snake }}::{{ $value.Name }};

#[derive(Default)]
pub struct {{ $a.Config }} {
    pub {{ $value.Field }}: String,
}

pub struct {{ $a.Struct }} {
    value: {{ $value.Name }},
}

impl {{ $a.Struct }} {
    pub fn new(config: {{ $a.Config }}) -> Self {
        Self {
            value: {{ $value.Name }} {
                {{ $value.Field }}: config.{{ $value.Field }},
            },
        }
    }
}

impl {{ $p.Name }} for {{ $a.Struct }} {
    fn get(&self) -> Result<{{ $value.Name }}, {{ $p.Error }}> {
        Ok(self.value.clone())
    }
}
{{ end -}}
