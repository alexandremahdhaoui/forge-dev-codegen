// Copyright 2026 Alexandre Mahdhaoui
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
	"fmt"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type parallelPort struct {
	Header  string
	Trait   string
	Snake   string
	Struct  string
	Calls   string
	Input   string
	Answer  string
	Injects bool
	HasIDs  bool
}

func (w *writer) addParallelPorts(wiring program.Wiring) error {
	for _, declared := range w.spec.ParallelPorts {
		user := fmt.Sprintf("%s port %q", controllers.ParallelKind, declared.Name)
		if err := portkinds.CheckCratesOf(w.srcDir, user, []string{"thiserror", "tokio"}); err != nil {
			return err
		}

		port := parallelPort{
			Header: header, Trait: declared.Name, Snake: rustname.Snake(declared.Name), Struct: declared.Name + rustname.Pascal(controllers.ParallelAdapter),
			Calls: declared.Calls, Input: rustOfType(declared.Input), Answer: "()", Injects: wiring.InjectErrors != nil, HasIDs: w.hasRequestIDs(),
		}
		if declared.Answer != nil {
			port.Answer = declared.Answer.Rust(rustOfType)
		}

		name := rustname.AdapterName(declared.Name, controllers.ParallelAdapter)

		if err := w.render(parallelTemplates, rustlayers.Port, port.Snake, "port", port); err != nil {
			return err
		}

		if err := w.render(parallelTemplates, rustlayers.Adapter, name, "adapter", port); err != nil {
			return err
		}

		if err := w.provide(cellmanifest.Port{Trait: port.Trait, Module: rustlayers.Port + "::" + port.Snake}); err != nil {
			return err
		}

		w.adapt(cellmanifest.Adapter{
			Name: name, Type: port.Struct, Module: rustlayers.Adapter + "::" + name, Implements: port.Trait, Calls: declared.Calls,
			Config: map[string]cellmanifest.ConfigField{cellmanifest.MaxConcurrentCallsField: cellmanifest.MaxConcurrentCalls(declared.Calls)},
		})
	}

	return nil
}

var parallelTemplates = template.Must(template.New("parallel").Parse(`
{{- define "port" -}}
{{ .Header }}

#[derive(Debug, thiserror::Error)]
#[error(transparent)]
pub struct {{ .Trait }}Error(pub Box<dyn std::error::Error + Send + Sync>);

#[cfg_attr(test, mockall::automock)]
pub trait {{ .Trait }}: Send + Sync {
    fn call_in_parallel(&self, inputs: Vec<{{ .Input }}>) -> Vec<Result<{{ .Answer }}, {{ .Trait }}Error>>;
}
{{ end -}}

{{- define "adapter" -}}
{{ .Header }}

use std::panic::{catch_unwind, AssertUnwindSafe};
use std::sync::{Condvar, Mutex, PoisonError};

use tokio::runtime::Handle;

use crate::port::{{ .Snake }}::{{ "{" }}{{ .Trait }}, {{ .Trait }}Error{{ "}" }};
{{- if .Injects }}
use crate::types::injection;
{{- end }}
{{- if .HasIDs }}
use ` + wire.PathOfRequestIDs + `::{keep, RequestIds};
{{- end }}

type Called = Result<{{ .Answer }}, Box<dyn std::error::Error + Send + Sync>>;

pub struct {{ .Struct }}Config {
    pub max_concurrent_calls: u32,
}

pub struct {{ .Struct }} {
    call: Box<dyn Fn({{ .Input }}) -> Called + Send + Sync>,
    free: Mutex<u32>,
    released: Condvar,
}

struct OpenCall<'a>(&'a {{ .Struct }});

impl {{ .Struct }} {
    pub fn new(config: {{ .Struct }}Config, call: impl Fn({{ .Input }}) -> Called + Send + Sync + 'static) -> Self {
        Self {
            call: Box::new(call),
            free: Mutex::new(config.max_concurrent_calls),
            released: Condvar::new(),
        }
    }

    fn open(&self) -> OpenCall<'_> {
        let free = self.free.lock().unwrap_or_else(PoisonError::into_inner);
        let mut free = self
            .released
            .wait_while(free, |free| *free == 0)
            .unwrap_or_else(PoisonError::into_inner);
        *free -= 1;

        OpenCall(self)
    }

    fn result_of(&self, input: {{ .Input }}) -> Called {
        catch_unwind(AssertUnwindSafe(|| (self.call)(input))).unwrap_or_else(|_| Err("the method {{ .Calls }} crashed".into()))
    }
}

impl Drop for OpenCall<'_> {
    fn drop(&mut self) {
        *self.0.free.lock().unwrap_or_else(PoisonError::into_inner) += 1;
        self.0.released.notify_one();
    }
}

impl {{ .Trait }} for {{ .Struct }} {
    fn call_in_parallel(&self, inputs: Vec<{{ .Input }}>) -> Vec<Result<{{ .Answer }}, {{ .Trait }}Error>> {
        let not_started = || Err({{ .Trait }}Error("no thread started for {{ .Calls }}".into()));
        let mut results: Vec<_> = inputs.iter().map(|_| not_started()).collect();
        let runtime = Handle::try_current().ok();
{{- if .Injects }}
        let wish = injection::current();
{{- end }}
{{- if .HasIDs }}
        let ids = RequestIds::current();
{{- end }}

        std::thread::scope(|scope| {
            for (result, input) in results.iter_mut().zip(inputs) {
                let open = self.open();
                let runtime = runtime.clone();
{{- if .Injects }}
                let wish = wish.clone();
{{- end }}
{{- if .HasIDs }}
                let ids = ids.clone();
{{- end }}
                let started = std::thread::Builder::new().spawn_scoped(scope, move || {
                    let _open = open;
                    let _entered = runtime.as_ref().map(Handle::enter);
{{- if .Injects }}
                    injection::keep(wish);
{{- end }}
{{- if .HasIDs }}
                    let _kept = keep(ids);
{{- end }}
                    *result = self.result_of(input).map_err({{ .Trait }}Error);
                });

                if let Err(error) = started {
                    eprintln!("{}", crate::types::logs::error(format_args!("starting a thread for {{ .Calls }}: {error}")));
                }
            }
        });

        results
    }
}
{{ end -}}
`))
