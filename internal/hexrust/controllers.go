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
	"fmt"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const controllerLayer = "controller"

type portView struct {
	Trait   string
	Snake   string
	IsStore bool
}

type methodView struct {
	Name      string
	Ident     string
	Pascal    string
	Signature string
	Passes    string

	SignatureWithPorts string
	InputType          string
	HasInput           bool
	HasSubject         bool
	Changes            bool
	ReadOnly           bool
}

type controllerView struct {
	Name    string
	Snake   string
	Imports []string
	Methods []methodView
	Ports   []portView
	Reads   bool
	Changes bool

	ReadOnlyFields []readOnlyField
}

type errorView struct {
	Header     string
	Errors     []errorFunctionView
	Login      bool
	PortErrors []portErrorView
	HasStores  bool

	AnswersErrors   bool
	HidesSecrets    bool
	CallsInParallel bool

	Unauthorized        controllers.StandardError
	InternalServerError controllers.StandardError
	ServiceUnavailable  controllers.StandardError
}

type portErrorView struct {
	Path    string
	OfAKind bool

	OfAController bool
}

type errorFunctionView struct {
	controllers.ErrorFunction
	controllers.DeclaredError

	Title string
}

func (c controllerView) HasPorts() bool { return c.Reads || len(c.Ports) > 0 }

func (c controllerView) HasReadOnlyMethods() bool {
	return c.HasPorts() && slices.ContainsFunc(c.Methods, func(m methodView) bool { return m.ReadOnly })
}

func (c controllerView) HasStores() bool {
	return slices.ContainsFunc(c.Ports, func(p portView) bool { return p.IsStore })
}

func (c controllerView) HasPreview() bool { return c.HasStores() && c.Changes }

func (e errorView) Refuses() bool { return e.Login || len(e.Errors) > 0 }

func (e errorView) Escapes() bool {
	return slices.ContainsFunc(e.Errors, func(f errorFunctionView) bool { return len(f.Shown) > 0 })
}

func (w *writer) viewOfController(c controllers.Controller) controllerView {
	use := w.functions.Command(c.Name)
	v := controllerView{Name: c.Name, Snake: c.Snake, Reads: use.Reads, Changes: use.Changes}
	imports := map[string]bool{"crate::controller::ControllerError": true}

	named := func(name string) string {
		imports["crate::types::"+rustname.Snake(name)+"::"+name] = true

		return name
	}

	for _, port := range c.Ports {
		v.Ports = append(v.Ports, portView{Trait: port, Snake: rustname.Snake(port), IsStore: w.isStore(port)})
	}

	v.ReadOnlyFields = w.readOnlyFields(c)

	for _, m := range c.Methods {
		method := methodView{Name: m.Name, Ident: m.Ident, Pascal: rustname.Pascal(m.Name), InputType: "()", HasInput: m.Input != "", HasSubject: m.Subject, Changes: m.Changes, ReadOnly: w.merged.OnlyReads(c.Name, m.Name)}
		ports, arguments, answer := "", "", "()"
		passes := []string{}

		switch {
		case v.HasPorts() && method.ReadOnly:
			ports = ", ports: &" + c.Name + "ReadOnlyPorts"
		case v.HasPorts():
			ports = ", ports: &" + c.Name + "Ports"
		}

		if m.Subject {
			arguments += ", subject: " + named(controllers.SubjectType)
			passes = append(passes, "subject")
		}

		if m.Input != "" {
			method.InputType = m.Input
			arguments += ", input: " + named(m.Input)
			passes = append(passes, "input")
		}

		if m.Changes {
			arguments += ", changes: &mut " + c.Name + "Changes"
			passes = append(passes, "changes")
			imports["crate::types::"+c.Snake+"_ports::"+c.Name+"Changes"] = true
		}

		if m.FailsAfter {
			arguments += ", failures: &mut Failures"
			passes = append(passes, "failures")
			imports["crate::"+wire.PathOfFailures] = true
		}

		if m.Answer != nil {
			answer = m.Answer.Rust(named)
		}

		if m.Stream != "" {
			answer = "crate::" + wire.PathOfEvents + "<" + named(m.Stream) + ">"
		}

		method.Signature = "fn " + m.Ident + "(&self" + arguments + ") -> Result<" + answer + ", ControllerError>"
		method.SignatureWithPorts = "fn " + m.Ident + "(&self" + ports + arguments + ") -> Result<" + answer + ", ControllerError>"
		method.Passes = strings.Join(passes, ", ")
		v.Methods = append(v.Methods, method)
	}

	v.Imports = sortedKeys(imports)

	return v
}

func (w *writer) addControllers() error {
	views := []controllerView{}

	for _, c := range w.spec.Controllers {
		if hasAStream(c) {
			if err := w.addEvents(); err != nil {
				return err
			}
		}

		v := w.viewOfController(c)
		views = append(views, v)
		data := map[string]any{"Header": header, "Controller": v}

		if err := w.renderController(c.Snake+"_controller", "controller", data, false, c.Name+"Controller"); err != nil {
			return err
		}

		exports := []string{c.Name + "ControllerImpl", c.Name + "ControllerPorts", c.Name + "ControllerWithPorts", c.Name + "Methods"}
		if v.HasPorts() {
			exports = append(exports, c.Name+"Ports")
		}

		if v.HasReadOnlyMethods() {
			exports = append(exports, c.Name+"ReadOnlyPorts")
		}

		for _, m := range v.Methods {
			if m.Changes {
				exports = append(exports, changesImplementation(c.Name, m.Name))
			}
		}

		if err := w.renderController(c.Snake+"_controller_impl", "controller_impl", data, true, exports...); err != nil {
			return err
		}

		w.handwritten = append(w.handwritten, c.Snake+"_controller")
	}

	if err := w.addReadOnlyPorts(views); err != nil {
		return err
	}

	shared := map[string]any{"Header": header}

	if w.spec.FailsAfter() {
		if err := w.render(controllerTemplates, "types", wire.ModuleOfFailures, "failures", shared); err != nil {
			return err
		}
	}

	if w.spec.Changes() {
		if err := w.renderController("changes", "changes_controller", shared, false); err != nil {
			return err
		}

		if err := w.renderController("changes_run", "changes_run", shared, true); err != nil {
			return err
		}
	}

	if w.spec.Login != nil {
		if err := w.renderController("authentication_controller", "authentication_controller", shared, false, authenticationController); err != nil {
			return err
		}

		if err := w.renderController("authentication_controller_impl", "authentication_controller_impl", shared, true, authenticationController+"Impl", authenticationController+"Ports"); err != nil {
			return err
		}
	}

	return w.planControllerError()
}

func changesImplementation(controller, method string) string {
	return controller + rustname.Pascal(method) + "ChangesImpl"
}

func (w *writer) planControllerError() error {
	v := errorView{
		Header: header, Login: w.spec.Login != nil, HasStores: len(w.spec.Stores) > 0, AnswersErrors: w.spec.AnswersErrors, CallsInParallel: len(w.spec.ParallelPorts) > 0,
		Unauthorized: controllers.Unauthorized, InternalServerError: controllers.InternalServerError, ServiceUnavailable: controllers.ServiceUnavailable,
	}

	for _, declared := range w.spec.Errors {
		v.Errors = append(v.Errors, errorFunctionView{ErrorFunction: declared.RustFunction(), DeclaredError: declared, Title: controllers.TitleOf(declared.Name)})
	}

	isOfAKind := map[string]bool{}

	for _, c := range w.spec.Controllers {
		if w.functions.Command(c.Name).Reads {
			isOfAKind["crate::port::failure::Cause"] = false
		}

		for _, name := range c.Ports {
			port, provided := w.merged.Ports[name]
			if !provided {
				return fmt.Errorf("controller %q: port %s is not declared, and no cell of src/adapter provides it", c.Name, name)
			}

			if !port.Port.Infallible {
				isOfAKind["crate::"+port.Port.Module+"::"+name+"Error"] = slices.ContainsFunc(w.spec.KindPorts, func(p portkinds.Port) bool { return p.Name == name })
			}
		}
	}

	if v.HasStores {
		isOfAKind["crate::port::"+transactionModule+"::TransactionError"] = false
	}

	if v.Login {
		isOfAKind["crate::port::ticket_verifier::"+crateports.TicketVerifierPort+"Error"] = true
	}

	if w.traces() {
		isOfAKind["crate::port::observability::ObservabilityError"] = false
	}

	if len(formatsOf(w.merged)) > 0 {
		isOfAKind["crate::port::formatter::FormatterError"] = false
	}

	for _, path := range sortedKeys(isOfAKind) {
		ofAController := slices.ContainsFunc(w.spec.ParallelPorts, func(p controllers.ParallelPort) bool {
			return path == "crate::port::"+rustname.Snake(p.Name)+"::"+p.Name+"Error"
		})
		v.PortErrors = append(v.PortErrors, portErrorView{Path: path, OfAKind: isOfAKind[path], OfAController: ofAController})
	}

	w.errors = v

	return nil
}

func (w *writer) renderControllerError(hidesSecrets bool) error {
	v := w.errors
	v.HidesSecrets = hidesSecrets

	exports := []string{"ControllerError"}
	if v.AnswersErrors {
		exports = append(exports, "ErrorAnswer")
	}

	if len(v.PortErrors) > 0 {
		exports = append(exports, "PortError")
	}

	if err := w.renderController("controller_error", "controller_error", v, false, exports...); err != nil {
		return err
	}

	if len(v.PortErrors) == 0 {
		return nil
	}

	return w.renderController("port_errors", "port_errors", v, true)
}

func (w *writer) renderController(alias, name string, data any, implementation bool, exports ...string) error {
	content, err := execute(controllerTemplates, name, data)
	if err != nil {
		return err
	}

	entry := modEntry{Module: generatedPrefix + "_" + alias, Exports: exports, Implementation: implementation}
	if len(exports) == 0 {
		entry.Alias = alias
	}

	return w.write(controllerLayer, entry, content)
}

var controllerTemplates = template.Must(template.New("controllers").Funcs(template.FuncMap{
	"quote":                 configgen.Quote,
	"changesImplementation": changesImplementation,
	"function":              controllers.FunctionOfAnErrorInRust,
	"snake":                 rustname.Snake,
}).Parse(`
{{- define "controller" -}}
{{ .Header }}

{{ with .Controller -}}
{{ range .Imports -}}
use {{ . }};
{{ end }}
#[cfg_attr(test, mockall::automock)]
pub trait {{ .Name }}Controller: Send + Sync {
{{- range .Methods }}
    {{ .Signature }};
{{- end }}
}
{{ end }}{{ end -}}

{{- define "failures" -}}
{{ .Header }}

#[derive(Debug, Default)]
pub struct Failures(Vec<String>);

impl Failures {
    pub fn fail_after(&mut self, text: impl Into<String>) {
        self.0.push(text.into());
    }

    pub fn texts(&self) -> &[String] {
        &self.0
    }
}
{{ end -}}

{{- define "controller_impl" -}}
{{ .Header }}
{{ with .Controller }}
{{- if or .HasPorts .Changes }}
use std::sync::Arc;

{{ end }}
{{- range .Imports -}}
use {{ . }};
{{ end }}
{{- if .Changes -}}
use crate::controller::changes::{ChangesController, ChangesError, CheckedChanges};
use crate::controller::changes_run;
use crate::port::run::Run;
use crate::types::{{ .Snake }}_ports::{{ .Name }}Settings;
{{ end -}}
use crate::controller::{{ .Name }}Controller;
{{ if .Reads -}}
use crate::port::{{ .Snake }}_reads::{{ .Name }}Reads;
{{ end }}
{{- if .HasStores -}}
use crate::port::transaction::{Transaction, Transactional};
{{ end }}
{{- range .Ports -}}
use crate::port::{{ .Snake }}::{{ .Trait }};
{{ end }}
{{- if .HasReadOnlyMethods }}{{ range .ReadOnlyFields }}{{ if .IsWrapped -}}
use crate::port::{{ .Snake }}_read_only::{{ .Trait }}ReadOnly;
{{ end }}{{ end }}{{ end }}
{{- if .HasPorts }}
pub struct {{ .Name }}Ports<'a> {
{{- if .Reads }}
    pub reads: &'a dyn {{ .Name }}Reads,
{{- end }}
{{- range .Ports }}
    pub {{ .Snake }}: &'a dyn {{ .Trait }},
{{- end }}
}
{{ end }}
{{- if .HasReadOnlyMethods }}
pub struct {{ .Name }}ReadOnlyPorts{{ if .ReadOnlyFields }}<'a>{{ end }} {
{{- range .ReadOnlyFields }}
    pub {{ .Name }}: {{ if .IsWrapped }}{{ .Trait }}ReadOnly<'a>{{ else }}&'a dyn {{ .Trait }}{{ end }},
{{- end }}
}

impl{{ if .ReadOnlyFields }}<'a> {{ .Name }}Ports<'a>{{ else }} {{ .Name }}Ports<'_>{{ end }} {
    pub fn read_only(&self) -> {{ .Name }}ReadOnlyPorts{{ if .ReadOnlyFields }}<'a>{{ end }} {
        {{ .Name }}ReadOnlyPorts {
{{- range .ReadOnlyFields }}
            {{ .Name }}: {{ if .IsWrapped }}{{ .Trait }}ReadOnly::new(self.{{ .Name }}){{ else }}self.{{ .Name }}{{ end }},
{{- end }}
        }
    }
}
{{ end }}
pub trait {{ .Name }}Methods {
{{- range .Methods }}
    {{ .SignatureWithPorts }};
{{- end }}
}

pub struct {{ .Name }}ControllerImpl;

pub struct {{ .Name }}ControllerPorts {
{{- if .Reads }}
    pub reads: Arc<dyn {{ .Name }}Reads>,
{{- end }}
{{- range .Ports }}
    pub {{ .Snake }}: Arc<dyn {{ if .IsStore }}Transactional<dyn {{ .Trait }}>{{ else }}{{ .Trait }}{{ end }}>,
{{- end }}
}

pub struct {{ .Name }}ControllerWithPorts{{ if .HasPorts }} {
    ports: {{ .Name }}ControllerPorts,
{{- if .HasPreview }}
    begin: fn() -> Transaction,
{{- end }}
}{{ else }};{{ end }}

impl {{ .Name }}ControllerWithPorts {
{{- if .HasPreview }}
    pub fn new(ports: {{ .Name }}ControllerPorts) -> Self {
        Self {
            ports,
            begin: Transaction::default,
        }
    }

    pub fn preview(ports: {{ .Name }}ControllerPorts) -> Self {
        Self {
            ports,
            begin: Transaction::preview,
        }
    }
{{- else }}
    pub fn new({{ if .HasPorts }}ports{{ else }}_{{ end }}: {{ .Name }}ControllerPorts) -> Self {
        Self{{ if .HasPorts }} { ports }{{ end }}
    }
{{- end }}
{{- if .HasPorts }}

    fn call<T>(&self, {{ if .HasStores }}transaction: Transaction, {{ end }}method: impl FnOnce(&{{ .Name }}Ports) -> Result<T, ControllerError>) -> Result<T, ControllerError> {
{{- if .HasStores }}
        let transaction = Arc::new(transaction);
{{- range .Ports }}{{ if .IsStore }}
        let {{ .Snake }} = self.ports.{{ .Snake }}.in_transaction(&transaction);
{{- end }}{{ end }}

        transaction.end(method(&{{ else }}
        method(&{{ end }}{{ .Name }}Ports {
{{- if .Reads }}
            reads: &*self.ports.reads,
{{- end }}
{{- range .Ports }}
            {{ .Snake }}: &*{{ if not .IsStore }}self.ports.{{ end }}{{ .Snake }},
{{- end }}
        }){{ if .HasStores }}){{ end }}
    }
{{- end }}
}
{{ $controller := . }}
impl {{ .Name }}Controller for {{ .Name }}ControllerWithPorts {
{{- range $i, $method := .Methods }}
{{- if $i }}
{{ end }}
    {{ .Signature }} {
{{- if $controller.HasPorts }}
        self.call({{ if $controller.HasStores }}{{ if .ReadOnly }}Transaction::read_only(){{ else }}{{ if .Changes }}(self.begin){{ else }}Transaction::default{{ end }}().by("{{ $controller.Name }}.{{ .Name }}", {{ if .HasSubject }}Some(&subject.id){{ else }}None{{ end }}){{ end }}, {{ end }}|ports| {{ $controller.Name }}Methods::{{ .Ident }}(&{{ $controller.Name }}ControllerImpl, {{ if .ReadOnly }}&ports.read_only(){{ else }}ports{{ end }}{{ if .Passes }}, {{ .Passes }}{{ end }}))
{{- else }}
        {{ $controller.Name }}Methods::{{ .Ident }}(&{{ $controller.Name }}ControllerImpl{{ if .Passes }}, {{ .Passes }}{{ end }})
{{- end }}
    }
{{- end }}
}
{{- range .Methods }}{{ if .Changes }}
{{- $name := changesImplementation $controller.Name .Name }}

pub struct {{ $name }} {
    controller: Arc<dyn {{ $controller.Name }}Controller>,
    run: Arc<dyn Run>,
    settings: {{ $controller.Name }}Settings,
}

impl {{ $name }} {
    pub fn new(controller: Arc<dyn {{ $controller.Name }}Controller>, run: Arc<dyn Run>, settings: {{ $controller.Name }}Settings) -> Self {
        Self {
            controller,
            run,
            settings,
        }
    }
}

impl ChangesController<{{ .InputType }}> for {{ $name }} {
    fn check(&self, {{ if .HasInput }}input{{ else }}_{{ end }}: &{{ .InputType }}) -> Result<Box<dyn CheckedChanges>, ChangesError> {
        let mut list = {{ $controller.Name }}Changes::new(&self.settings);

        self.controller
            .{{ .Ident }}({{ if .HasInput }}input.clone(), {{ end }}&mut list)
            .map_err(ChangesError::refused)?;

        changes_run::check(&*self.run, list.into_list())
    }
}
{{- end }}{{ end }}
{{ end }}{{ end -}}

{{- define "controller_error" -}}
{{ .Header }}

#[derive(Debug, thiserror::Error)]
#[error(transparent)]
pub struct ControllerError(Reason);

#[derive(Debug, thiserror::Error)]
enum Reason {
{{- if .Refuses }}
    #[error("{message}")]
    Refused {
        error_type: &'static str,
{{- if .AnswersErrors }}
        answer: ErrorAnswer,
{{- end }}
        message: String,
    },
{{- end }}
{{- if .PortErrors }}
    #[error(transparent)]
    Port(Box<dyn std::error::Error + Send + Sync>),

    #[error("{message}")]
    Unavailable {
        message: &'static str,
        #[source]
        source: Box<dyn std::error::Error + Send + Sync>,
    },
{{- end }}
}
{{- if .AnswersErrors }}

#[derive(Clone, Debug)]
pub struct ErrorAnswer {
    pub http_status: u16,
    pub title: &'static str,
    pub is_standard: bool,
    pub retry_after: Option<u32>,
    pub values: Vec<(&'static str, String)>,
}
{{- if or .Login .PortErrors }}

fn standard(http_status: u16, title: &'static str) -> ErrorAnswer {
    ErrorAnswer {
        http_status,
        title,
        is_standard: true,
        retry_after: None,
        values: Vec::new(),
    }
}
{{- end }}
{{- end }}

impl ControllerError {
    pub fn {{ function "error_type" }}(&self) -> &'static str {
        match self.0 {
{{- if .Refuses }}
            Reason::Refused { error_type, .. } => error_type,
{{- end }}
{{- if .PortErrors }}
            Reason::Port(_) => "{{ .InternalServerError.Name }}",
            Reason::Unavailable { .. } => "{{ .ServiceUnavailable.Name }}",
{{- end }}
        }
    }
{{- if .AnswersErrors }}

    pub fn {{ function "answer" }}(&self) -> ErrorAnswer {
        match self.0 {
{{- if .Refuses }}
            Reason::Refused { ref answer, .. } => answer.clone(),
{{- end }}
{{- if .PortErrors }}
            Reason::Port(_) => standard({{ .InternalServerError.HTTPStatus }}, "{{ .InternalServerError.Title }}"),
            Reason::Unavailable { .. } => standard({{ .ServiceUnavailable.HTTPStatus }}, "{{ .ServiceUnavailable.Title }}"),
{{- end }}
        }
    }
{{- end }}
{{- if .HidesSecrets }}

    pub(super) fn {{ function "with_hidden" }}(self, {{ if or .Refuses .PortErrors }}secrets{{ else }}_{{ end }}: &crate::controller::HiddenSecrets) -> Self {
        match self.0 {
{{- if .Refuses }}
            Reason::Refused {
                error_type,
{{- if .AnswersErrors }}
                mut answer,
{{- end }}
                message,
            } => Self(Reason::Refused {
                error_type,
{{- if .AnswersErrors }}
                answer: {
                    for (_, value) in &mut answer.values {
                        *value = secrets.in_text(value);
                    }

                    answer
                },
{{- end }}
                message: secrets.in_text(&message),
            }),
{{- end }}
{{- if .PortErrors }}
            Reason::Port(error) => Self(Reason::Port(secrets.in_error(&*error).into())),
            Reason::Unavailable { message, source } => Self(Reason::Unavailable {
                message,
                source: secrets.in_error(&*source).into(),
            }),
{{- end }}
        }
    }
{{- end }}
{{- if .Login }}

    pub(super) fn {{ function "login_refused" }}(reason: &str) -> Self {
        Self(Reason::Refused {
            error_type: "{{ .Unauthorized.Name }}",
{{- if .AnswersErrors }}
            answer: standard({{ .Unauthorized.HTTPStatus }}, "{{ .Unauthorized.Title }}"),
{{- end }}
            message: format!("verifying the ticket: refused: {reason}"),
        })
    }
{{- end }}
{{- range $error := .Errors }}

    pub fn {{ .Function }}({{ range $i, $name := .Arguments }}{{ if $i }}, {{ end }}{{ $name }}: impl std::fmt::Display{{ end }}) -> Self {
        Self(Reason::Refused {
            error_type: "{{ .Name }}",
{{- if $.AnswersErrors }}
            answer: ErrorAnswer {
                http_status: {{ .HTTPStatus }},
                title: "{{ .Title }}",
                is_standard: false,
                retry_after: {{ if .RetryAfter }}Some({{ .RetryAfter }}){{ else }}None{{ end }},
                values: {{ if .Values }}vec![{{ range $i, $name := .Values }}{{ if $i }}, {{ end }}("{{ $name }}", {{ index $error.Arguments $i }}.to_string()){{ end }}]{{ else }}Vec::new(){{ end }},
            },
{{- end }}
{{- if .Shown }}
            message: format!({{ quote .Format }}{{ range .Shown }}, escaped(&{{ . }}){{ end }}),
{{- else }}
            message: {{ quote .Format }}.to_string(),
{{- end }}
        })
    }
{{- end }}
}
{{- if .PortErrors }}

pub trait PortError: std::error::Error + Send + Sync + 'static {
    fn {{ function "unavailable" }}(&self) -> Option<&'static str>;
{{- if .CallsInParallel }}

    fn {{ function "into_source" }}(self) -> Box<dyn std::error::Error + Send + Sync>
    where
        Self: Sized,
    {
        Box::new(self)
    }
{{- end }}
}

impl<E: PortError> From<E> for ControllerError {
    fn {{ function "from" }}(error: E) -> Self {
        let message = error.unavailable();
{{- if .CallsInParallel }}

        match error.into_source().downcast::<Self>() {
            Ok(error) => *error,
            Err(source) => Self(match message {
                Some(message) => Reason::Unavailable { message, source },
                None => Reason::Port(source),
            }),
        }
{{- else }}
        let source = Box::new(error);

        Self(match message {
            Some(message) => Reason::Unavailable { message, source },
            None => Reason::Port(source),
        })
{{- end }}
    }
}
{{- end }}
{{- if or .Escapes .HidesSecrets }}

{{ if .HidesSecrets }}pub(super) {{ end }}fn escaped(value: &(impl std::fmt::Display + ?Sized)) -> String {
    let shown = |part: &str| {
        let text = part.trim_end_matches(['"', '\\']);
        let quoted = format!("{text:?}");

        [&quoted[1..quoted.len() - 1], &part[text.len()..]].concat()
    };

    value.to_string().split_inclusive(['"', '\\']).map(shown).collect()
}
{{- end }}
{{ end -}}

{{- define "port_errors" -}}
{{ .Header }}

use crate::controller::PortError;
{{- if .HasStores }}
use crate::port::transaction::Busy;
{{- end }}
{{ range .PortErrors }}
impl PortError for {{ .Path }} {
    fn unavailable(&self) -> Option<&'static str> {
{{- if .OfAController }}
        None
    }

    fn into_source(self) -> Box<dyn std::error::Error + Send + Sync> {
        self.0
{{- else if .OfAKind }}
        match self {
            Self::Unavailable { reason, .. } => Some(reason),
            _ => None,
        }
{{- else if $.HasStores }}
        busy(self)
{{- else }}
        None
{{- end }}
    }
}
{{ end }}
{{- if .HasStores }}
fn busy(error: &(dyn std::error::Error + 'static)) -> Option<&'static str> {
    std::iter::successors(Some(error), |error| error.source())
        .any(|error| error.is::<Busy>())
        .then_some("the database is busy, try again")
}
{{ end }}
{{- end -}}

{{- define "authentication_controller" -}}
{{ .Header }}

use crate::controller::ControllerError;
use crate::types::subject::Subject;

#[cfg_attr(test, mockall::automock)]
pub trait AuthenticationController: Send + Sync {
    fn authenticate(&self, ticket: &str) -> Result<Subject, ControllerError>;
}
{{ end -}}

{{- define "authentication_controller_impl" -}}
{{ .Header }}

use std::sync::Arc;

use crate::controller::{AuthenticationController, ControllerError};
use crate::port::ticket_verifier::{TicketVerifier, TicketVerifierError};
use crate::types::subject::Subject;

pub struct AuthenticationControllerPorts {
    pub ticket_verifier: Arc<dyn TicketVerifier>,
}

pub struct AuthenticationControllerImpl {
    ticket_verifier: Arc<dyn TicketVerifier>,
}

impl AuthenticationControllerImpl {
    pub fn new(ports: AuthenticationControllerPorts) -> Self {
        Self {
            ticket_verifier: ports.ticket_verifier,
        }
    }
}

impl AuthenticationController for AuthenticationControllerImpl {
    fn authenticate(&self, ticket: &str) -> Result<Subject, ControllerError> {
        self.ticket_verifier.verify(ticket).map_err(|error| match error {
            TicketVerifierError::Refused { reason, .. } => ControllerError::login_refused(&reason),
            error => error.into(),
        })
    }
}
{{ end -}}
{{- define "changes_controller" -}}
{{ .Header }}

use std::error::Error;

use crate::types::run::{RunReport, ShownChange};

pub const UNFINISHED: &str = "The command stopped before its end";

#[derive(Debug, thiserror::Error)]
#[error("{result}")]
pub struct ChangesError {
    pub result: &'static str,
    pub kept: Vec<String>,
    #[source]
    pub source: Box<dyn Error + Send + Sync>,
}

#[cfg_attr(test, mockall::automock)]
pub trait StateController: Send + Sync {
    fn warning(&self) -> Option<String>;
    fn recover(&self) -> Result<RunReport, ChangesError>;
}

#[cfg_attr(test, mockall::automock)]
pub trait ChangesController<Input: Send + Sync + 'static>: Send + Sync {
    fn check(&self, input: &Input) -> Result<Box<dyn CheckedChanges>, ChangesError>;
}

#[cfg_attr(test, mockall::automock)]
pub trait CheckedChanges: Send {
    fn show(&self) -> Vec<ShownChange>;
    fn failures(&self) -> Vec<String>;
    fn perform(self: Box<Self>) -> Result<RunReport, ChangesError>;
}

impl ChangesError {
    pub fn refused(source: impl Error + Send + Sync + 'static) -> Self {
        Self {
            result: "Nothing changed",
            kept: Vec::new(),
            source: Box::new(source),
        }
    }

    pub fn is_unfinished(&self) -> bool {
        self.result == UNFINISHED
    }
}
{{ end -}}

{{- define "changes_run" -}}
{{ .Header }}

use std::sync::Arc;

use crate::controller::changes::{ChangesError, CheckedChanges, StateController, UNFINISHED};
use crate::port::run::{CheckedRun, Run, RunError};
use crate::types::run::{Change, RunReport, ShownChange};

pub struct StateControllerImpl {
    run: Arc<dyn Run>,
}

struct CheckedList(Box<dyn CheckedRun>);

impl From<RunError> for ChangesError {
    fn from(error: RunError) -> Self {
        let (result, kept) = match &error {
            RunError::Busy | RunError::Refused { .. } => ("Nothing changed", Vec::new()),
            RunError::WentBack { report, .. } => ("Stopped", report.kept.clone()),
            RunError::Stopped { .. } | RunError::NotSent { .. } => (UNFINISHED, Vec::new()),
        };

        Self {
            result,
            kept,
            source: Box::new(error),
        }
    }
}

impl StateControllerImpl {
    pub fn new(run: Arc<dyn Run>) -> Self {
        Self { run }
    }
}

impl StateController for StateControllerImpl {
    fn warning(&self) -> Option<String> {
        self.run.warning()
    }

    fn recover(&self) -> Result<RunReport, ChangesError> {
        Ok(self.run.recover()?)
    }
}

impl CheckedChanges for CheckedList {
    fn show(&self) -> Vec<ShownChange> {
        self.0.show()
    }

    fn failures(&self) -> Vec<String> {
        self.0.failures()
    }

    fn perform(self: Box<Self>) -> Result<RunReport, ChangesError> {
        Ok(self.0.perform()?)
    }
}

pub(crate) fn check(run: &dyn Run, changes: Vec<Change>) -> Result<Box<dyn CheckedChanges>, ChangesError> {
    Ok(Box::new(CheckedList(run.check(changes)?)))
}
{{ end -}}

`))
