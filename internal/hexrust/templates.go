// Copyright 2024 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package hexrust

import (
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/healthchecks"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
)

var functions = template.FuncMap{
	"stopSource":        func() string { return healthchecks.RustStop },
	"controllersBefore": controllersBefore,
}

var templates = template.Must(template.New("hexrust").Funcs(rustlayers.TemplateFunctions).Funcs(functions).Parse(`
{{- define "lib" -}}
{{ .Header }}

{{ mounts .Modules }}
{{- end -}}

{{- define "layer_mod" -}}
{{ .Header }}
{{ lints .Layer }}
{{ range .Cells }}
{{ if .Target }}#[cfg(target_os = "{{ .Target }}")]
{{ end }}pub mod {{ .Name }};
{{- end }}
{{- range .Entries }}
{{ if .Implementation }}{{ implementation $.Layer }}{{ end }}pub mod {{ .Module }};
{{- end }}
{{- range .Handwritten }}

{{ implementation $.Layer }}mod {{ . }};
{{- end }}
{{- range .Entries }}

{{ if .Implementation }}{{ implementation $.Layer }}{{ end }}pub use {{ .Module }}{{ if .Alias }} as {{ .Alias }}{{ else }}::{{ "{" }}{{ range $i, $e := .Exports }}{{ if $i }}, {{ end }}{{ $e }}{{ end }}{{ "}" }}{{ end }};
{{- end }}
{{ end -}}

{{- define "config_mod" -}}
{{ .Header }}
{{ lints "config" }}

pub mod zz_generated_config;

pub use zz_generated_config::*;
{{ end -}}

{{- define "build" -}}
{{ .Header }}

#![allow(clippy::disallowed_methods)]
{{ range .BuildScripts }}
include!("{{ .Path }}");
{{- end }}

fn directory_of(cell: &str) -> Result<std::path::PathBuf, Box<dyn std::error::Error>> {
    let directory = std::path::PathBuf::from(std::env::var("OUT_DIR")?).join(cell);
    std::fs::create_dir_all(&directory)?;

    Ok(directory)
}

fn main() -> Result<(), Box<dyn std::error::Error>> {
{{- range .BuildScripts }}
    {{ .Fn }}(&directory_of("{{ .Cell }}")?).map_err(|source| format!("building cell {{ .Cell }}: {source}"))?;
{{- end }}

    Ok(())
}
{{ end -}}

{{- define "main" -}}
{{ .Header }}
{{ lints "main" }}
{{ if .Drivers }}
use std::sync::Arc;

use anyhow::{bail, Context};
{{ else }}
use anyhow::Context;
{{ end }}
use {{ .Crate }}::config::{{ .ConfigType }};
{{- range .Imports }}
use {{ . }};
{{- end }}
{{ if .Drivers }}
{{ template "runtime" . }} {
{{- if .Secrets }}
    let mut secrets = {{ .Crate }}::controller::HiddenSecrets::default();
{{ end }}
    if let Err(error) = {{ if .Traces }}end_after_a_crash({{ end }}run({{ if .Secrets }}&mut secrets{{ end }}){{ if .Traces }}){{ end }}.await {
{{- else }}
fn main() {
    if let Err(error) = run() {
{{- end }}
        eprintln!("{}", {{ .Crate }}::types::logs::error_of_the_program("{{ .Binary }}", &{{ if .Secrets }}secrets.in_error{{ else }}error_chain{{ end }}(&*error)));
        std::process::exit(1);
    }
}
{{ if not .Secrets }}{{ template "error_chain" }}{{ end }}{{ if .Drivers }}{{ template "stop" . }}{{ end }}{{ template "log_panics" . }}{{ if .ReadsDirectory }}{{ template "directory" }}{{ end }}{{ if .HasTargets }}{{ template "runs_only_on" }}{{ end }}
{{ if .Drivers }}async {{ end }}fn run({{ if .Secrets }}secrets: &mut {{ .Crate }}::controller::HiddenSecrets{{ end }}) -> anyhow::Result<()> {
{{- if .Traces }}
    {{ .Crate }}::types::logs::write_as(json_line);
    log_panics({{ if .HidesSecrets }}secrets.clone(){{ end }});
{{ end }}
    let mut args = Vec::new();

    for (at, word) in std::env::args_os().enumerate().skip(1) {
        match word.into_string() {
            Ok(word) => args.push(word),
            Err(_) => return Err(anyhow::anyhow!("the argument {at} is not valid UTF-8")),
        }
    }

    {{ if .Drivers }}let config = {{ end }}{{ .ConfigType }}::load(&args).context("loading the configuration")?;
{{- if .Secrets }}
    *secrets = {{ .Crate }}::controller::HiddenSecrets::new(vec![{{ template "secrets" .Secrets }}]);
    log_panics(secrets.clone());
{{- end }}
{{ template "health" . }}{{ template "ports" . }}{{ template "controllers" . }}
{{- if .Drivers }}{{ template "serve" . }}{{ end }}
    Ok(())
}
{{ end -}}

{{- define "runtime" }}fn main() {
    let runtime = tokio::runtime::Builder::new_multi_thread()
        .enable_all()
        .max_blocking_threads(tokio::sync::Semaphore::MAX_PERMITS)
        .build();

    match runtime {
        Ok(runtime) => runtime.block_on(run_program()),
        Err(error) => {
            eprintln!("{{ .Binary }}: starting the async runtime: {error}");
            std::process::exit(1);
        }
    }
}

async fn run_program(){{ end -}}

{{- define "secrets" }}{{ range $i, $s := . }}{{ if $i }}, {{ end }}{{ $s }}{{ end }}{{ end -}}

{{- define "error_chain" }}
fn error_chain(error: &dyn std::error::Error) -> String {
    let mut parts = vec![error.to_string()];
    let mut source = error.source();

    while let Some(current) = source {
        parts.push(current.to_string());
        source = current.source();
    }

    parts.join(": ")
}
{{ end -}}

{{- define "stop" }}
{{ stopSource }}
{{- if .AnswersRequests }}
` + wire.LogTheEnd + `

fn log_requests(running: &std::sync::Mutex<Vec<(&'static str, LogTheEnd)>>) {
    for (operation, log_the_end) in running.lock().unwrap_or_else(std::sync::PoisonError::into_inner).iter() {
        eprintln!("{}", {{ .Crate }}::types::logs::error(format_args!("ending {operation}: it still runs {STOP_LIMIT:?} after the stop signal")));
        log_the_end();
    }
}
{{ end }}
{{- if .Traces }}
async fn end_after_a_crash<T>(server: impl std::future::Future<Output = T>) -> T {
    let mut server = std::pin::pin!(server);

    std::future::poll_fn(|context| {
        let polled = std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| server.as_mut().poll(context)));

        polled.unwrap_or_else(|_| std::process::exit(1))
    })
    .await
}

fn random_number() -> u64 {
    std::hash::BuildHasher::hash_one(&std::hash::RandomState::new(), ())
}

fn now() -> (std::time::SystemTime, std::time::Instant) {
    (std::time::SystemTime::now(), std::time::Instant::now())
}

struct LastData {
{{- if .SendsEvents }}
    events: Option<{{ .Crate }}::driver::outbox::OutboxDriver>,
{{- end }}
    observability: Arc<dyn Observability + Send + Sync>,
}

fn close(last_data: &std::sync::Mutex<LastData>) {
    let {{ if .SendsEvents }}mut {{ end }}last_data = last_data.lock().unwrap_or_else(std::sync::PoisonError::into_inner);
{{- if .SendsEvents }}

    if let Some(events) = last_data.events.take() {
        events.stop();
    }
{{ end }}
    if let Err(error) = last_data.observability.close() {
        eprintln!("{}", {{ .Crate }}::types::logs::error(format_args!("{:#}", anyhow::Error::new(error).context("sending the last metrics and traces"))));
    }
}

fn json_line(line: &{{ .Crate }}::types::logs::Line) -> String {
    {{ .Crate }}::adapter::log_lines::json_of(env!("CARGO_BIN_NAME"), env!("CARGO_PKG_VERSION"), line)
}
{{ end }}
{{- end -}}

{{- define "log_panics" }}
{{- if or .Traces .HidesSecrets }}
{{- if .HidesSecrets }}
static SECRETS_OF_A_PANIC: std::sync::Mutex<Option<{{ .Crate }}::controller::HiddenSecrets>> = std::sync::Mutex::new(None);
{{ end }}
fn log_panics({{ if .HidesSecrets }}secrets: {{ .Crate }}::controller::HiddenSecrets{{ end }}) {
{{- if .HidesSecrets }}
    let mut known = SECRETS_OF_A_PANIC.lock().unwrap_or_else(std::sync::PoisonError::into_inner);
    let secrets = known.take().unwrap_or_default().with(&secrets);
    *known = Some(secrets.clone());
{{ end }}
    std::panic::set_hook(Box::new({{ if .HidesSecrets }}move {{ end }}|panic| {
        let trace = std::backtrace::Backtrace::capture();
        let trace = match trace.status() {
            std::backtrace::BacktraceStatus::Captured => format!("\n{trace}"),
            _ => String::new(),
        };
        let text = {{ if .HidesSecrets }}secrets.in_text(&format!("{panic}{trace}")){{ else }}format!("{panic}{trace}"){{ end }};

        eprintln!("{}", {{ .Crate }}::types::logs::error(format_args!("{text}")));
    }));
}
{{ end }}
{{- end -}}

{{- define "health" }}{{ if .Listens }}
    let health = {{ .Crate }}::driver::health::HealthDriver::start(&config.health_addr, || std::process::exit(1))
        .context("starting the health checks, which read {{ .HealthSources }} or the config file")?;
{{ end }}{{ end -}}

{{- define "runs_only_on" }}
#[allow(dead_code)]
fn runs_only_on<T>(system: &str, adapter: &str) -> anyhow::Result<T> {
    Err(anyhow::anyhow!("building the adapter {adapter}: it runs only on {system}"))
}
{{ end -}}

{{- define "directory" }}
fn directory(parameter: &str, path: &str) -> anyhow::Result<std::path::PathBuf> {
    std::path::absolute(path).with_context(|| format!("reading the parameter {parameter}"))
}
{{ end -}}

{{- define "ports" }}{{ if .Injects }}
    let injection = config.inject_errors.then(|| {
        eprintln!("{}", {{ .Crate }}::types::logs::warn(format_args!("{{ .Binary }}: a test can make the ports of this program fail, because {{ .InjectVariable }} is true")));

        Arc::new({{ .Crate }}::adapter::injection::Injection::default())
    });
{{ end }}{{ range .Databases }}
    let {{ .Kind }}_database = {{ $.Crate }}::adapter::{{ .Kind }}::{{ .Type }}::default();
{{ end }}{{ range .Ports }}
{{- if .BuiltBefore }}{{ template "controllers" (controllersBefore . $.Crate $.Secrets) }}{{ end }}
{{- if .ReadsSetting }}
    let {{ .Var }}: Arc<dyn {{ .Trait }} + Send + Sync> =
{{- range .Candidates }} Arc::new({{ .New }}({{ .ConfigType }} {
{{- range .Fields }}
        {{ .Name }}: {{ .Expr }},
{{- end }}
    }));
{{ end }}
{{- else }}
    let {{ .Var }}: Arc<dyn {{ template "port_type" . }} + Send + Sync> = match config.{{ .ConfigVar }}.as_str() {
{{- range .Candidates }}
{{- if .Target }}
        #[cfg(not(target_os = "{{ .Target }}"))]
        "{{ .Word }}" => runs_only_on("{{ .Target }}", "{{ .Name }}")?,
        #[cfg(target_os = "{{ .Target }}")]
{{- end }}
        "{{ .Word }}" => Arc::new(
            {{ .New }}({{ .ConfigType }} {
{{- range .Fields }}
                {{ .Name }}: {{ .Expr }},
{{- end }}
            }{{ with .Database }}, &{{ . }}_database{{ end }}{{ range .PortVars }}, {{ . }}.clone(){{ end }}{{ with .Calls }}, {
                let called = {{ .Controller }}.clone();
                move |input| called.{{ .Method }}(input).map_err(Into::into)
            }{{ end }})
{{- if .Fallible }}
            .context("building the {{ .Name }} adapter of {{ $.Binary }}")?,
{{- else }},
{{- end }}
        ),
{{- end }}
{{- if $.HidesWrongWords }}
        _ => bail!(
            "{{ .Unknown }}, expected {{ .Names }}. The value is not shown because it may contain a secret"
        ),
{{- else }}
        other => bail!(
            "{{ .Unknown }} {other:?}, expected {{ .Names }}"
        ),
{{- end }}
    };
{{ end }}{{ if .Injected }}
    let {{ .Var }}: Arc<dyn {{ template "port_type" . }} + Send + Sync> = match &injection {
{{- if .IsStore }}
        Some(injection) => Arc::new({{ $.Crate }}::adapter::injection::InjectedStore::new({{ .Var }}, injection.clone(), |real, injection| {
            Arc::new({{ $.Crate }}::adapter::{{ .Var }}_injected::{{ .Trait }}Injected::new(real, injection))
        })),
{{- else }}
        Some(injection) => Arc::new({{ $.Crate }}::adapter::{{ .Var }}_injected::{{ .Trait }}Injected::new({{ .Var }}, injection.clone())),
{{- end }}
        None => {{ .Var }},
    };
{{ end }}{{ end }}{{ end -}}

{{- define "port_type" }}{{ if .IsStore }}Transactional<dyn {{ .Trait }}>{{ else }}{{ .Trait }}{{ end }}{{ end -}}

{{- define "controllers" }}{{ range .Controllers }}{{ if not .IsBuiltByAPort }}
{{- with .Settings }}
    let {{ .Var }} = {{ .Name }}Settings {
{{- range .Fields }}
        {{ .Name }}: {{ .Expr }},
{{- end }}
    };
{{- end }}
    let {{ .Var }}: Arc<dyn {{ .Trait }} + Send + Sync> =
        Arc::new({{ .Impl }}::{{ if .IsPreview }}preview{{ else }}new{{ end }}({{ .PortsType }} {
{{- with .Settings }}{{ if .Reads }}
            reads: Arc::new({{ .Name }}ReadsSystem::new({{ .Var }}{{ if .Kept }}.clone(){{ end }}){{ if .AnswersOnce }}.that_answers_each_request_once(){{ end }}),
{{- end }}{{ end }}
{{- range .PortVars }}
            {{ . }}: {{ . }}.clone(),
{{- end }}
        }));
{{- if $.Secrets }}
    let {{ .Var }}: Arc<dyn {{ .Trait }} + Send + Sync> =
        Arc::new({{ $.Crate }}::controller::{{ .Trait }}WithHiddenSecrets::new({{ .Var }}, secrets.clone()));
{{- end }}
{{ end }}{{ end }}{{ end -}}

{{- define "serve" }}
{{- if .AnswersRequests }}
    let running = Arc::<std::sync::Mutex<Vec<(&'static str, LogTheEnd)>>>::default();
    let unfinished = running.clone();
{{- end }}
{{- if .Traces }}
{{- if .SendsEvents }}
    let outboxes = {{ .Crate }}::adapter::outbox_sqlite::OutboxInSqlite::all_of(&sqlite_database)?;
    let senders = outboxes.into_iter().map(|outbox| {
        let ports = {{ .Crate }}::controller::OutboxControllerPorts {
            observability: observability.clone(),
            outbox: Arc::new(outbox),
        };

        Arc::new({{ .Crate }}::controller::OutboxControllerImpl::new(ports)) as Arc<dyn {{ .Crate }}::controller::OutboxController>
    });
    let events = {{ .Crate }}::driver::outbox::OutboxDriver::start(senders.collect(), now, || std::process::exit(1)).context("starting the part that sends the events")?;
{{- end }}
    let last_data = Arc::new(std::sync::Mutex::new(LastData {
{{- if .SendsEvents }}
        events: Some(events),
{{- end }}
        observability,
    }));
    let data_after_the_limit = last_data.clone();
{{- end }}
    let stopped = stop_after_a_signal({{ if or .AnswersRequests .Traces }}move || {
{{- if .AnswersRequests }}
        log_requests(&unfinished);
{{- end }}
{{- if .Traces }}
        close(&data_after_the_limit);
{{- end }}
    }{{ else }}|| {}{{ end }}).context("preparing the signals that stop {{ .Binary }}")?;
    let mut servers = tokio::task::JoinSet::new();
{{ range .Drivers }}
    if config.{{ .EnabledKey }} {
        let mut {{ .Var }} = {{ .Type }}::new({{ .Type }}Parts {
            config: {{ .ConfigType }} {
{{- range .Fields }}
                {{ .Name }}: {{ .Expr }},
{{- end }}
            },
{{- if .Traces }}
            random_number,
            now,
{{- end }}
{{- range .Controllers }}
            {{ . }}: {{ . }}.clone(),
{{- end }}
        });

        {{ .Var }}
            .bind()
            .await
            .context("binding the {{ .Name }} driver{{ if .Settings }}, which reads {{ range $i, $s := .Settings }}{{ if $i }}, {{ end }}{{ $s }}{{ end }} or the config file{{ end }}")?;

        {{ .Var }}
            .announce()
            .context("announcing the {{ .Name }} driver")?;
{{- if .Drains }}

        {{ .Var }}.stop_with(stopped.clone());
{{- end }}
{{- if .AnswersRequests }}
        {{ .Var }}.list_running_in(running.clone());
{{- end }}
{{- if and .Wraps $.Injects }}

        if injection.is_some() {
            {{ .Var }}.wrap_with({{ $.Crate }}::driver::injection::with_injection);
        }
{{- end }}

{{- if .Drains }}

        servers.spawn(async move { {{ .Var }}.serve().await.context("serving the {{ .Name }} driver") });
{{- else }}

        let mut stopping = stopped.clone();

        servers.spawn(async move {
            tokio::select! {
                biased;
                ended = {{ .Var }}.serve() => ended.context("serving the {{ .Name }} driver"),
                _ = stopping.changed() => Ok(()),
            }
        });
{{- end }}
    }
{{ end }}
    if servers.is_empty() {
        bail!("starting {{ .Binary }}: every driver is disabled, enable at least one of {{ range $i, $d := .Drivers }}{{ if $i }}, {{ end }}{{ $d.Name }}{{ end }}");
    }

{{- if .Listens }}

    health.ready_until(stopped);
{{- end }}

{{- if .Traces }}

    let mut result = Ok(());

    while let Some(ended) = servers.join_next().await {
        result = ended.context("joining a driver").and_then(|served| served);

        if result.is_err() {
            break;
        }
    }

    tokio::task::block_in_place(|| close(&last_data));
    result?;
{{- else }}

    while let Some(ended) = servers.join_next().await {
        ended.context("joining a driver")??;
    }
{{- end }}
{{ end -}}
`))
