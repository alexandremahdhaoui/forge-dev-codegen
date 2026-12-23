{{- define "memory" -}}
{{ .Header }}
{{ $p := .Port }}{{ $a := .Adapter }}{{ $instant := .Spec.instant }}{{ $span := .Spec.span }}
use std::sync::atomic::{AtomicI64, Ordering};

use {{ .CratePath }}port::{{ $p.Snake }}::{{ "{" }}{{ $p.Name }}, {{ $p.Error }}{{ "}" }};
use {{ .CratePath }}types::{{ $instant.Snake }}::{{ $instant.Name }};
use {{ .CratePath }}types::{{ $span.Snake }}::{{ $span.Name }};

const STEP: i64 = 1;

#[derive(Default)]
pub struct {{ $a.Config }} {
    pub {{ $instant.Field }}: i64,
}

pub struct {{ $a.Struct }} {
    {{ $instant.Field }}: AtomicI64,
}

impl {{ $a.Struct }} {
    pub fn new(config: {{ $a.Config }}) -> Self {
        Self {
            {{ $instant.Field }}: AtomicI64::new(config.{{ $instant.Field }}),
        }
    }
}

impl {{ $p.Name }} for {{ $a.Struct }} {
    fn now(&self) -> Result<{{ $instant.Name }}, {{ $p.Error }}> {
        Ok({{ $instant.Name }} {
            {{ $instant.Field }}: self.{{ $instant.Field }}.fetch_add(STEP, Ordering::Relaxed),
        })
    }

    fn elapsed(&self, request: {{ $instant.Name }}) -> Result<{{ $span.Name }}, {{ $p.Error }}> {
        let now = self.{{ $instant.Field }}.load(Ordering::Relaxed);

        let {{ $span.Field }} = now
            .checked_sub(request.{{ $instant.Field }})
            .filter(|{{ $span.Field }}| *{{ $span.Field }} >= 0)
            .ok_or_else(|| {{ $p.Error }}::Refused {
                method: "elapsed".to_string(),
                reason: format!("{} is not a moment this clock has reached", request.{{ $instant.Field }}),
            })?;

        Ok({{ $span.Name }} { {{ $span.Field }} })
    }
}
{{ end -}}

{{- define "system" -}}
{{ .Header }}
{{ $p := .Port }}{{ $a := .Adapter }}{{ $instant := .Spec.instant }}{{ $span := .Spec.span }}
use std::time::{SystemTime, UNIX_EPOCH};

use {{ .CratePath }}port::{{ $p.Snake }}::{{ "{" }}{{ $p.Name }}, {{ $p.Error }}{{ "}" }};
use {{ .CratePath }}types::{{ $instant.Snake }}::{{ $instant.Name }};
use {{ .CratePath }}types::{{ $span.Snake }}::{{ $span.Name }};

#[derive(Default)]
pub struct {{ $a.Config }} {}

#[derive(Default)]
pub struct {{ $a.Struct }} {}

impl {{ $a.Struct }} {
    pub fn new(_config: {{ $a.Config }}) -> Self {
        Self {}
    }
}

impl {{ $p.Name }} for {{ $a.Struct }} {
    fn now(&self) -> Result<{{ $instant.Name }}, {{ $p.Error }}> {
        let since_epoch = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .map_err(|source| {{ $p.Error }}::Call {
                method: "now".to_string(),
                source: Box::new(source),
            })?;

        let {{ $instant.Field }} = i64::try_from(since_epoch.as_millis()).map_err(|source| {{ $p.Error }}::Call {
            method: "now".to_string(),
            source: Box::new(source),
        })?;

        Ok({{ $instant.Name }} { {{ $instant.Field }} })
    }

    fn elapsed(&self, request: {{ $instant.Name }}) -> Result<{{ $span.Name }}, {{ $p.Error }}> {
        let now = self.now()?;

        let {{ $span.Field }} = now
            .{{ $instant.Field }}
            .checked_sub(request.{{ $instant.Field }})
            .filter(|{{ $span.Field }}| *{{ $span.Field }} >= 0)
            .ok_or_else(|| {{ $p.Error }}::Refused {
                method: "elapsed".to_string(),
                reason: format!("{} is not a moment this clock has reached", request.{{ $instant.Field }}),
            })?;

        Ok({{ $span.Name }} { {{ $span.Field }} })
    }
}
{{ end -}}
