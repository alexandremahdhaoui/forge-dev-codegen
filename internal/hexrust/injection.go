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
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/surface"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	injectionModule = "injection"
	injectedText    = "a test injects this error"
)

type injectedPort struct {
	Header  string
	Trait   string
	Snake   string
	Error   string
	Uses    []string
	Methods []injectedMethod
}

type injectedMethod struct {
	Ident    string
	Takes    string
	Answers  string
	ReadOnly bool
	Unproven bool
	Keeps    []string
	Failure  string
	Refusal  string
	Others   []injectedError
}

type injectedError struct {
	Name string
	Rust string
}

func (m injectedMethod) Name() string { return surface.Camel(strings.TrimPrefix(m.Ident, "r#")) }

func (m injectedMethod) Source() string {
	if strings.Contains(m.Failure, "Box::new(source)") {
		return "source"
	}

	return "_"
}

func (m injectedMethod) Passes() string {
	names := []string{}

	for argument := range strings.SplitSeq(m.Takes, ", ") {
		if name, _, isArgument := strings.Cut(argument, ": "); isArgument {
			names = append(names, name)
		}
	}

	return strings.Join(names, ", ")
}

func (w *writer) injectInto(port injectedPort) {
	w.describe(port)
	port.Header, port.Snake = header, rustname.Snake(port.Trait)
	w.injected = append(w.injected, port)
}

func (w *writer) addInjection(wiring program.Wiring) error {
	if wiring.InjectErrors == nil {
		w.injected = nil

		return nil
	}

	if len(w.injected) == 0 {
		return fmt.Errorf("the wiring holds injectErrors, and no port of this program can fail on request, remove the key")
	}

	if err := portkinds.CheckCratesOf(w.srcDir, "the injection of errors", []string{"serde", "serde_json", "thiserror"}); err != nil {
		return err
	}

	for _, port := range w.injected {
		if err := w.render(injectionTemplates, rustlayers.Adapter, port.Snake+"_injected", "port", port); err != nil {
			return err
		}
	}

	hasClients := slices.ContainsFunc(w.injected, func(port injectedPort) bool {
		return slices.ContainsFunc(port.Methods, func(m injectedMethod) bool { return m.Refusal != "" })
	})
	notValid := controllers.RequestNotValid.Name
	view := map[string]any{
		"Header": header, "Ports": w.injected, "HasStores": len(w.spec.Stores) > 0, "HasClients": hasClients,
		"TypeOfNotValid": controllers.PlaceOfOwnTypes + notValid, "TitleOfNotValid": controllers.TitleOf(notValid), "ContentTypeOfAnError": controllers.ContentTypeOfAnError,
	}

	for _, layer := range []string{rustlayers.Types, rustlayers.Adapter} {
		if err := w.render(injectionTemplates, layer, injectionModule, layer, view); err != nil {
			return err
		}
	}

	if !slices.ContainsFunc(sortedKeys(w.merged.Drivers), func(name string) bool { return w.merged.Drivers[name].Driver.Wraps }) {
		return nil
	}

	content, err := execute(injectionTemplates, rustlayers.Driver, view)
	if err != nil {
		return err
	}

	w.addDriver(injectionModule, content)

	return nil
}

func boxed(variant string, fields ...string) string {
	return variant + " { " + strings.Join(append(fields, "source: Box::new(source)"), ", ") + " }"
}

func owned(field, text string) string { return field + ": " + configgen.Quote(text) + ".to_string()" }

func (v storeView) injected() injectedPort {
	types, port, failed := v.Row, v.Port+", "+v.Port+"Error", v.Port+"Error::"
	if v.HasSecret {
		types = v.Held + ", " + v.Row
	}

	if v.Cursor != "" {
		port += ", " + v.Cursor
	}

	missing := injectedError{Name: "missing", Rust: failed + "Missing { key: kept_key }"}
	put := injectedMethod{
		Ident: "put", Takes: "v: " + v.Held, Answers: "()", Keeps: []string{"let kept_key = v." + v.KeyIdent + ".clone();"}, Failure: boxed(failed+"Put", "id: kept_key"),
	}

	if at := slices.IndexFunc(v.Lookups, func(lookup lookupView) bool { return !lookup.Page }); at != -1 {
		put.Keeps = append(put.Keeps, "let kept_values = "+v.Lookups[at].Values+";")
		put.Others = []injectedError{{Name: "duplicate", Rust: failed + "Duplicate { " + owned("lookup", v.Lookups[at].ByJoined) + ", values: kept_values }"}}
	}

	p := injectedPort{
		Trait:   v.Port,
		Uses:    []string{"port::" + v.PortSnake + "::{" + port + "}", "types::" + v.HeldSnake + "::{" + types + "}"},
		Methods: []injectedMethod{put},
	}

	if v.HasSecret {
		update := put
		update.Ident, update.Takes, update.Others = "update", "v: "+v.Row, append(slices.Clone(put.Others), missing)
		p.Methods = append(p.Methods, update)
	}

	key, keeps := v.KeyIdent+": &str", []string{"let kept_key = " + v.KeyIdent + ".to_string();"}
	p.Methods = append(p.Methods,
		injectedMethod{Ident: "get", Takes: key, Answers: "Option<" + v.Row + ">", ReadOnly: true, Keeps: keeps, Failure: boxed(failed+"Get", "id: kept_key")},
		injectedMethod{Ident: "delete", Takes: key, Answers: "()", Keeps: keeps, Failure: boxed(failed+"Delete", "id: kept_key"), Others: []injectedError{missing}},
	)

	for _, lookup := range v.Lookups {
		m := injectedMethod{Ident: lookup.Method, Takes: lookup.Args, Answers: "Option<" + v.Row + ">", ReadOnly: true, Failure: boxed(failed + "PageAll")}

		if !lookup.All {
			m.Keeps = []string{"let kept_value = " + lookup.ValueExpr + ";"}
			m.Failure = boxed(failed+"Lookup", owned("by", lookup.ByJoined), "value: kept_value")
		}

		if lookup.Page {
			m.Answers = "Vec<" + v.Row + ">"
			m.Takes = strings.TrimPrefix(m.Takes+", after: "+v.PageAfter+", limit: Option<i64>", ", ")
		}

		p.Methods = append(p.Methods, m)
	}

	return p
}

func (v feedView) injected() injectedPort {
	failed, keeps := v.Port+"Error::", []string{"let kept_key = key.to_string();"}

	return injectedPort{
		Trait: v.Port,
		Uses:  []string{"port::" + v.PortSnake + "::{" + v.Port + ", " + v.Port + "Error}", "types::" + v.Snake + "::" + v.Name},
		Methods: []injectedMethod{
			{Ident: "subscribe", Takes: "key: &str", Answers: "crate::" + wire.PathOfEvents + "<" + v.Name + ">", ReadOnly: true, Keeps: keeps, Failure: boxed(failed+"Subscribe", "key: kept_key")},
			{Ident: "publish", Takes: "key: &str, event: " + v.Name, Answers: "()", Keeps: keeps, Failure: boxed(failed+"Publish", "key: kept_key")},
		},
	}
}

func (v clientView) injected(portModule string) injectedPort {
	p := injectedPort{
		Trait: v.Trait,
		Uses:  []string{portModule + "::{" + v.Trait + ", " + v.Trait + "Error}", v.Messages + "::{" + strings.Join(v.Types, ", ") + "}"},
	}

	for _, method := range v.Methods {
		m := injectedMethod{Ident: method.Ident, Takes: "request: " + method.Request, Answers: method.Reply, ReadOnly: method.ReadOnly}
		fields := owned("operation", m.Name()) + ", " + owned("message", injectedText)
		m.Failure = v.Trait + "Error::Runtime { " + fields + ", source: Some(Box::new(source)) }"
		m.Refusal = v.Trait + "Error::Refused { " + fields + ", error_type: error_type.to_string() }"

		p.Methods = append(p.Methods, m)
	}

	return p
}

func injectedKind(port portkinds.Port) injectedPort {
	methods, types := port.RustMethods()
	p := injectedPort{Trait: port.Name, Uses: []string{"port::" + rustname.Snake(port.Name) + "::{" + port.Name + ", " + port.Error + "}"}}

	for _, held := range types {
		p.Uses = append(p.Uses, "types::"+held.Snake()+"::"+held.Name)
	}

	for _, method := range methods {
		p.Methods = append(p.Methods, injectedMethod{
			Ident: method.Name, Takes: method.Args, Answers: method.Answers, ReadOnly: true, Failure: boxed(port.Error+"::Call", owned("method", method.Name)),
			Others: []injectedError{{Name: "refused", Rust: port.Error + "::Refused { " + owned("method", method.Name) + ", " + owned("reason", injectedText) + " }"}},
		})
	}

	return p
}

func (p concretePort) injected() injectedPort {
	port := injectedPort{Trait: p.Trait, Uses: []string{"port::" + p.Snake + "::{" + p.Trait + ", " + p.Trait + "Error}"}}

	for _, method := range p.Methods {
		takes := []string{}
		for _, argument := range method.Takes {
			takes = append(takes, argument.Name+": "+argument.Expr)
		}

		port.Methods = append(port.Methods, injectedMethod{
			Ident: method.Name, Takes: strings.Join(takes, ", "), Answers: method.Answers, Unproven: true, Failure: boxed(p.Trait + "Error::Call"),
		})
	}

	return port
}

func injectedTokenSource() injectedPort {
	trait := crateports.TokenSourcePort

	return injectedPort{
		Trait:   trait,
		Uses:    []string{crateports.TokenSourceModule + "::{" + trait + ", " + trait + "Error}"},
		Methods: []injectedMethod{{Ident: "token", Answers: "String", ReadOnly: true, Failure: trait + "Error::Unavailable { " + owned("reason", injectedText) + " }"}},
	}
}

var injectionTemplates = template.Must(template.New("injection").Funcs(template.FuncMap{"text": configgen.Quote}).Parse(`
{{- define "port" -}}
{{ .Header }}

use std::sync::Arc;

use crate::adapter::injection::Injection;
{{- range .Uses }}
use crate::{{ . }};
{{- end }}

pub struct {{ .Trait }}Injected {
    real: Arc<dyn {{ .Trait }} + Send + Sync>,
    injection: Arc<Injection>,
}

impl {{ .Trait }}Injected {
    pub fn new(real: Arc<dyn {{ .Trait }} + Send + Sync>, injection: Arc<Injection>) -> Self {
        Self { real, injection }
    }
}

impl {{ .Trait }} for {{ .Trait }}Injected {
{{- $trait := .Trait }}
{{- range $i, $m := .Methods }}
{{- if $i }}
{{ end }}
    fn {{ .Ident }}(&self{{ if .Takes }}, {{ .Takes }}{{ end }}) -> Result<{{ .Answers }}, {{ $trait }}Error> {
{{- range .Keeps }}
        {{ . }}
{{- end }}

        self.injection.around(
            "{{ $trait }}.{{ .Name }}",
            || self.real.{{ .Ident }}({{ .Passes }}),
{{- if .Others }}
            |error, source| match error {
{{- range .Others }}
                {{ text .Name }} => {{ .Rust }},
{{- end }}
                _ => {{ .Failure }},
            },
{{- else if .Refusal }}
            |error, source| match error {
                "failure" => {{ .Failure }},
                error_type => {{ .Refusal }},
            },
{{- else }}
            |_, {{ .Source }}| {{ .Failure }},
{{- end }}
        )
    }
{{- end }}
}
{{ end -}}

{{- define "types" -}}
{{ .Header }}

use std::cell::RefCell;
use std::future::Future;
use std::pin::Pin;
use std::sync::Arc;
use std::task::{Context, Poll};
use std::time::Duration;

pub const HEADER: &str = "forge-injection";

pub const VARIABLE: &str = "FORGE_INJECTION";

const CALLS: &[(&str, &[&str])] = &[
{{- range $port := .Ports }}{{ range .Methods }}
    ("{{ $port.Trait }}.{{ .Name }}", {{ if .Refusal }}EACH_TYPE_OF_A_SERVER{{ else }}&["failure"{{ range .Others }}, {{ text .Name }}{{ end }}]{{ end }}),
{{- end }}{{ end }}
];
{{- if .HasClients }}

const EACH_TYPE_OF_A_SERVER: &[&str] = &[];
{{- end }}

#[derive(Debug, Clone, Copy, PartialEq, Eq, serde::Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum When {
    BeforeCall,
    AfterCall,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, serde::Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum Every {
    Every,
}

#[derive(Debug, Clone, Copy, PartialEq, serde::Deserialize)]
#[serde(
    untagged,
    deny_unknown_fields,
    expecting = "calls is the word every, or holds the number first, or holds the numbers rate and seed"
)]
pub enum Calls {
    Every(Every),
    First { first: u64 },
    Random { rate: f64, seed: u64 },
}

#[derive(Debug, Clone, PartialEq, serde::Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct Rule {
    pub port: String,
    pub error: Option<String>,
    pub when: Option<When>,
    #[serde(default, deserialize_with = "time_of")]
    pub delay: Option<Duration>,
    pub calls: Calls,
}

#[derive(Debug, Clone, PartialEq, serde::Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct Wish {
    pub id: String,
    pub rules: Vec<Rule>,
}

#[derive(Debug, thiserror::Error)]
pub enum WishError {
    #[error("reading the injection: {0}")]
    Json(#[from] serde_json::Error),
    #[error("reading the injection: {0}")]
    Rule(String),
}

fn time_of<'de, D: serde::Deserializer<'de>>(deserializer: D) -> Result<Option<Duration>, D::Error> {
    let text: String = serde::Deserialize::deserialize(deserializer)?;

    let read = match (text.strip_suffix("ms"), text.strip_suffix('s')) {
        (Some(number), _) => number.parse().map(Duration::from_millis),
        (None, Some(number)) => number.parse().map(Duration::from_secs),
        (None, None) => text.parse().map(|_: u64| Duration::ZERO),
    };

    match read {
        Ok(time) if !time.is_zero() => Ok(Some(time)),
        _ => Err(serde::de::Error::custom(format!(
            "the delay {text:?} is no time, write a whole number with ms or s, for example 400ms"
        ))),
    }
}

impl Rule {
    fn check(&self) -> Result<(), String> {
        let port = &self.port;

        let Some((_, errors)) = CALLS.iter().find(|(call, _)| call == port) else {
            let calls: Vec<&str> = CALLS.iter().map(|(call, _)| *call).collect();

            return Err(format!("this program has no call {port:?}, the calls are {}", calls.join(", ")));
        };

        match (&self.error, self.when, self.delay) {
            (Some(error), _, _) if {{ if .HasClients }}*errors != EACH_TYPE_OF_A_SERVER && {{ end }}!errors.contains(&error.as_str()) => {
                Err(format!("the call {port} has no error {error:?}, its errors are {}", errors.join(", ")))
            }
            (Some(_), None, _) => Err(format!("the rule of {port} has an error and no when, write beforeCall or afterCall")),
            (None, Some(_), _) => Err(format!("the rule of {port} has the key when and no error")),
            (None, None, None) => Err(format!("the rule of {port} has no error and no delay")),
            _ => match self.calls {
                Calls::First { first: 0 } => Err(format!("the rule of {port} has first 0, so the rule never applies")),
                Calls::Random { rate, .. } if !(rate > 0.0 && rate <= 1.0) => {
                    Err(format!("the rule of {port} has the rate {rate}, a rate is more than 0 and at most 1"))
                }
                _ => Ok(()),
            },
        }
    }

    pub fn applies(&self, number: u64) -> bool {
        match self.calls {
            Calls::Every(_) => true,
            Calls::First { first } => number <= first,
            Calls::Random { rate, seed } => fraction(seed, number) < rate,
        }
    }
}

fn fraction(seed: u64, number: u64) -> f64 {
    let mut mixed = seed.wrapping_add(number.wrapping_mul(0x9e37_79b9_7f4a_7c15));
    mixed = (mixed ^ (mixed >> 30)).wrapping_mul(0xbf58_476d_1ce4_e5b9);
    mixed = (mixed ^ (mixed >> 27)).wrapping_mul(0x94d0_49bb_1331_11eb);

    ((mixed ^ (mixed >> 31)) >> 11) as f64 / (1_u64 << 53) as f64
}

pub fn wish_of(text: &str) -> Result<Arc<Wish>, WishError> {
    let wish: Wish = serde_json::from_str(text)?;

    if wish.id.is_empty() || wish.rules.is_empty() {
        return Err(WishError::Rule("the injection needs an id and at least one rule".to_string()));
    }

    wish.rules.iter().try_for_each(Rule::check).map_err(WishError::Rule)?;

    Ok(Arc::new(wish))
}

thread_local! {
    static CURRENT: RefCell<Option<Arc<Wish>>> = const { RefCell::new(None) };
}

pub fn current() -> Option<Arc<Wish>> {
    CURRENT.with(|current| current.borrow().clone())
}

pub fn keep(wish: Option<Arc<Wish>>) -> Option<Arc<Wish>> {
    CURRENT.with(|current| current.replace(wish))
}

pub struct Carried<F> {
    wish: Option<Arc<Wish>>,
    future: Pin<Box<F>>,
}

impl<F: Future> Carried<F> {
    pub fn new(wish: Option<Arc<Wish>>, future: F) -> Self {
        Self { wish, future: Box::pin(future) }
    }
}

impl<F: Future> Future for Carried<F> {
    type Output = F::Output;

    fn poll(mut self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<F::Output> {
        let _back = PutBack(keep(self.wish.clone()));

        self.future.as_mut().poll(context)
    }
}

struct PutBack(Option<Arc<Wish>>);

impl Drop for PutBack {
    fn drop(&mut self) {
        keep(self.0.take());
    }
}
{{ end -}}

{{- define "adapter" -}}
{{ .Header }}

use std::collections::HashMap;
use std::sync::{ {{- if .HasStores }}Arc, {{ end }}Mutex, PoisonError};

{{ if .HasStores }}use crate::port::transaction::{Transaction, Transactional};
{{ end }}use crate::types::injection::{current, When};

#[derive(Debug, thiserror::Error)]
#[error("the test {wish:?} injects this error into {call}")]
pub struct Injected {
    wish: String,
    call: &'static str,
}

#[derive(Default)]
pub struct Injection {
    calls: Mutex<HashMap<(String, &'static str), u64>>,
}

impl Injection {
    pub fn around<T, E>(
        &self,
        call: &'static str,
        real: impl FnOnce() -> Result<T, E>,
        error_named: impl FnOnce(&str, Injected) -> E,
    ) -> Result<T, E> {
        let Some(wish) = current() else {
            return real();
        };

        let number = self.number_of(&wish.id, call);

        let Some(rule) = wish.rules.iter().find(|rule| rule.port == call && rule.applies(number)) else {
            return real();
        };

        if let Some(delay) = rule.delay {
            std::thread::sleep(delay);
        }

        let Some(error) = &rule.error else {
            return real();
        };

        if rule.when == Some(When::AfterCall) {
            real()?;
        }

        Err(error_named(error, Injected { wish: wish.id.clone(), call }))
    }

    fn number_of(&self, wish: &str, call: &'static str) -> u64 {
        let mut calls = self.calls.lock().unwrap_or_else(PoisonError::into_inner);
        let number = calls.entry((wish.to_string(), call)).or_insert(0);
        *number += 1;

        *number
    }
}
{{- if .HasStores }}

pub struct InjectedStore<Store: ?Sized> {
    real: Arc<dyn Transactional<Store>>,
    injection: Arc<Injection>,
    inject: fn(Arc<Store>, Arc<Injection>) -> Arc<Store>,
}

impl<Store: ?Sized> InjectedStore<Store> {
    pub fn new(
        real: Arc<dyn Transactional<Store>>,
        injection: Arc<Injection>,
        inject: fn(Arc<Store>, Arc<Injection>) -> Arc<Store>,
    ) -> Self {
        Self { real, injection, inject }
    }
}

impl<Store: ?Sized> Transactional<Store> for InjectedStore<Store> {
    fn in_transaction(&self, transaction: &Arc<Transaction>) -> Arc<Store> {
        (self.inject)(self.real.in_transaction(transaction), self.injection.clone())
    }
}
{{- end }}
{{ end -}}

{{- define "driver" -}}
{{ .Header }}

use axum::extract::Request;
use axum::http::header::CONTENT_TYPE;
use axum::http::StatusCode;
use axum::middleware::{from_fn, Next};
use axum::response::{IntoResponse, Response};
use axum::Router;

use crate::types::injection::{wish_of, Carried, HEADER};

pub fn with_injection(router: Router) -> Router {
    router.layer(from_fn(carry))
}

async fn carry(request: Request, next: Next) -> Response {
    let sent = request
        .headers()
        .get(HEADER)
        .map(|sent| String::from_utf8_lossy(sent.as_bytes()).into_owned());

    match sent.as_deref().map(wish_of).transpose() {
        Ok(wish) => Carried::new(wish, next.run(request)).await,
        Err(error) => {
            let answer = serde_json::json!({
                "type": "{{ .TypeOfNotValid }}",
                "title": "{{ .TitleOfNotValid }}",
                "status": StatusCode::BAD_REQUEST.as_u16(),
                "detail": error.to_string(),
            });

            (StatusCode::BAD_REQUEST, [(CONTENT_TYPE, "{{ .ContentTypeOfAnError }}")], answer.to_string()).into_response()
        }
    }
}
{{ end -}}
`))
