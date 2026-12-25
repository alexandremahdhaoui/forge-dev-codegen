{{- define "setting" -}}
{{ .Header }}
{{ $p := .Port }}{{ $a := .Adapter }}{{ $setting := .Spec.setting }}
use {{ .CratePath }}port::{{ $p.Snake }}::{{ $p.Name }};

pub struct {{ $a.Config }} {
    pub setting: {{ $setting.Rust }},
}

pub struct {{ $a.Struct }} {
    setting: {{ $setting.Rust }},
}

impl {{ $a.Struct }} {
    pub fn new(config: {{ $a.Config }}) -> Self {
        Self {
            setting: config.setting,
        }
    }
}

impl {{ $p.Name }} for {{ $a.Struct }} {
    fn get(&self) -> {{ $setting.Rust }} {
        self.setting{{ if not $setting.Copy }}.clone(){{ end }}
    }
}
{{ end -}}
