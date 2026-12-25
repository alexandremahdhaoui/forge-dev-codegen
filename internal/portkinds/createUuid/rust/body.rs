{{- define "memory" -}}
{{ .Header }}

use std::sync::atomic::{AtomicU64, Ordering};

use {{ .CratePath }}port::{{ .Port.Snake }}::{{ .Port.Name }};

#[derive(Default)]
pub struct {{ .Adapter.Config }} {}

pub struct {{ .Adapter.Struct }} {
    created: AtomicU64,
}

impl {{ .Adapter.Struct }} {
    pub fn new(config: {{ .Adapter.Config }}) -> Self {
        let {{ .Adapter.Config }} {} = config;

        Self {
            created: AtomicU64::new(0),
        }
    }
}

impl {{ .Port.Name }} for {{ .Adapter.Struct }} {
    fn create(&self) -> String {
        let number = self.created.fetch_add(1, Ordering::Relaxed) + 1;

        format!("00000000-0000-4000-8000-{number:012x}")
    }
}
{{ end -}}

{{- define "system" -}}
{{ .Header }}

use {{ .CratePath }}port::{{ .Port.Snake }}::{{ .Port.Name }};

#[derive(Default)]
pub struct {{ .Adapter.Config }} {}

#[derive(Default)]
pub struct {{ .Adapter.Struct }} {}

impl {{ .Adapter.Struct }} {
    pub fn new(config: {{ .Adapter.Config }}) -> Self {
        let {{ .Adapter.Config }} {} = config;

        Self {}
    }
}

impl {{ .Port.Name }} for {{ .Adapter.Struct }} {
    fn create(&self) -> String {
        uuid::Uuid::new_v4().to_string()
    }
}
{{ end -}}
