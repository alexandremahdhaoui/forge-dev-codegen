{{- define "memory" -}}
{{ .Header }}

use std::sync::atomic::{AtomicU64, Ordering};

use {{ .CratePath }}port::{{ .Port.Snake }}::{{ .Port.Name }};

#[derive(Default)]
pub struct {{ .Adapter.Config }} {}

pub struct {{ .Adapter.Struct }} {
    count: AtomicU64,
}

impl {{ .Adapter.Struct }} {
    pub fn new(config: {{ .Adapter.Config }}) -> Self {
        let {{ .Adapter.Config }} {} = config;

        Self {
            count: AtomicU64::new(0),
        }
    }
}

impl {{ .Port.Name }} for {{ .Adapter.Struct }} {
    fn next(&self) -> u64 {
        self.count.fetch_add(1, Ordering::Relaxed) + 1
    }
}
{{ end -}}
