{{- define "loaded" -}}
{{ .Header }}

use {{ .CratePath }}port::{{ .Port.Snake }}::{{ .Port.Name }};

pub struct {{ .Adapter.Config }} {
    pub face: i64,
}

pub struct {{ .Adapter.Struct }} {
    face: u64,
}

impl {{ .Adapter.Struct }} {
    pub fn new(config: {{ .Adapter.Config }}) -> Self {
        Self {
            face: config.face.unsigned_abs(),
        }
    }
}

impl {{ .Port.Name }} for {{ .Adapter.Struct }} {
    fn roll(&self) -> u64 {
        self.face
    }
}
{{ end -}}
