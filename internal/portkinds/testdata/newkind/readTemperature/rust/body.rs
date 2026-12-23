{{- define "fixed" -}}
{{ .Header }}
{{ $held := .Spec.temperature }}
use {{ .CratePath }}port::{{ .Port.Snake }}::{{ "{" }}{{ .Port.Name }}, {{ .Port.Error }}{{ "}" }};
use {{ .CratePath }}types::{{ $held.Snake }}::{{ $held.Name }};

pub struct {{ .Adapter.Config }} {
    pub {{ $held.Field }}: i64,
}

pub struct {{ .Adapter.Struct }} {
    {{ $held.Field }}: i64,
}

impl {{ .Adapter.Struct }} {
    pub fn new(config: {{ .Adapter.Config }}) -> Self {
        Self {
            {{ $held.Field }}: config.{{ $held.Field }},
        }
    }
}

impl {{ .Port.Name }} for {{ .Adapter.Struct }} {
    fn read(&self, place: &str) -> Result<{{ $held.Name }}, {{ .Port.Error }}> {
        if place != "{{ .Spec.fixed.place }}" {
            return Err({{ .Port.Error }}::Refused {
                method: "read".to_string(),
                reason: "no thermometer stands there".to_string(),
            });
        }

        Ok({{ $held.Name }} {
            {{ $held.Field }}: self.{{ $held.Field }},
        })
    }
}
{{ end -}}
