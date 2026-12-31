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
	"maps"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

func (w *writer) hasRequestIDs() bool {
	return w.traces() || slices.ContainsFunc(slices.Collect(maps.Values(w.merged.Ports)), func(p cellmanifest.PortEntry) bool { return len(p.Port.Rpcs) > 0 })
}

func (w *writer) addRequestIDs() error {
	if !w.hasRequestIDs() {
		return nil
	}

	return w.render(requestIDsTemplate, rustlayers.Types, wire.ModuleOfRequestIDs, "request_ids", map[string]any{"Header": header})
}

func RustRequestIDs() (string, error) {
	var text strings.Builder
	if err := requestIDsTemplate.Execute(&text, map[string]any{"Header": ""}); err != nil {
		return "", fmt.Errorf("rendering the request ids: %w", err)
	}

	return text.String(), nil
}

var requestIDsTemplate = template.Must(template.New("request_ids").Parse(`{{ .Header }}

use std::cell::RefCell;
use std::future::Future;
use std::pin::Pin;
use std::sync::{Arc, OnceLock};
use std::task::{Context, Poll};

thread_local! {
    static CURRENT: RefCell<Option<Arc<RequestIds>>> = const { RefCell::new(None) };
}

#[derive(Debug, PartialEq, Eq)]
pub struct RequestIds {
    pub request_id: String,
    pub trace_id: String,
    pub span_id: String,
    pub parent_span_id: Option<String>,
    pub trace_flags: String,
    pub operation: OnceLock<&'static str>,
    pub user_id: OnceLock<String>,
    has_ended: OnceLock<()>,
}

impl RequestIds {
    pub fn after(trace_parent: Option<&str>, random_number: fn() -> u64) -> Self {
        let random_id = || format!("{:016x}", random_number() | 1);
        let (trace_id, parent_span_id, trace_flags) = match trace_parent.and_then(parts_of) {
            Some([trace_id, span_id, flags]) => (trace_id.to_string(), Some(span_id.to_string()), flags.to_string()),
            None => (random_id() + &random_id(), None, "01".to_string()),
        };

        Self {
            request_id: random_id(),
            trace_id,
            span_id: random_id(),
            parent_span_id,
            trace_flags,
            operation: OnceLock::new(),
            user_id: OnceLock::new(),
            has_ended: OnceLock::new(),
        }
    }

    pub fn end(&self) -> bool {
        self.has_ended.set(()).is_ok()
    }

    pub fn log_in(&self, user_id: &str) {
        if is_a_uuid(user_id) {
            let _ = self.user_id.set(user_id.to_string());
        }
    }

    pub fn belong_to(&self, operation: &'static str) {
        let _ = self.operation.set(operation);
    }

    pub fn current() -> Option<Arc<Self>> {
        CURRENT.with_borrow(Clone::clone)
    }

    pub fn trace_parent(&self) -> String {
        format!("00-{}-{}-{}", self.trace_id, self.span_id, self.trace_flags)
    }
}

pub struct WithIds<F> {
    ids: Option<Arc<RequestIds>>,
    work: Pin<Box<F>>,
}

pub fn with_ids<F: Future>(ids: Option<Arc<RequestIds>>, work: F) -> WithIds<F> {
    WithIds {
        ids,
        work: Box::pin(work),
    }
}

impl<F: Future> Future for WithIds<F> {
    type Output = F::Output;

    fn poll(mut self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<F::Output> {
        let _kept = keep(self.ids.clone());

        self.work.as_mut().poll(context)
    }
}

#[must_use]
pub struct KeptIds(Option<Arc<RequestIds>>);

pub fn keep(ids: Option<Arc<RequestIds>>) -> KeptIds {
    KeptIds(CURRENT.replace(ids))
}

impl Drop for KeptIds {
    fn drop(&mut self) {
        CURRENT.set(self.0.take());
    }
}

fn is_a_uuid(text: &str) -> bool {
    text.len() == 36
        && text.bytes().enumerate().all(|(at, byte)| match at {
            8 | 13 | 18 | 23 => byte == b'-',
            _ => byte.is_ascii_hexdigit(),
        })
}

fn parts_of(trace_parent: &str) -> Option<[&str; 3]> {
    let parts: Vec<&str> = trace_parent.split('-').collect();
    let [version, trace_id, span_id, flags] = parts[..] else {
        return None;
    };

    let is_hex = |text: &str, length: usize| {
        text.len() == length && text.bytes().all(|byte| matches!(byte, b'0'..=b'9' | b'a'..=b'f'))
    };
    let is_id = |text: &str, length: usize| is_hex(text, length) && text.bytes().any(|byte| byte != b'0');

    (version == "00" && is_id(trace_id, 32) && is_id(span_id, 16) && is_hex(flags, 2)).then_some([trace_id, span_id, flags])
}
`))
