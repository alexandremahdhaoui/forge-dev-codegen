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

package clirust

import (
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const hiddenSecret = "hidden"

type toolView struct {
	Name        string
	Description string
	Snake       string
	Schema      string
	MCP         commands.MCP
	Answer      string
	Conversion  string
}

type answerWriter struct {
	program controllers.Spec
	written []answerView
}

type answerView struct {
	controllers.Type
	Fields []answerField
}

type answerField struct {
	Name  string
	Value string
}

func (v *cellView) addTool(c commands.Command, declared []commands.Command, tool cellmanifest.Tool) error {
	if !c.IsTool() {
		return nil
	}

	schema, err := c.InputOfTheTool(declared, tool)
	if err != nil {
		return err
	}

	v.Tools = append(v.Tools, toolView{Name: cellmanifest.ToolNameOf(c.Name), Description: c.Description, Snake: rustname.Snake(c.Name), Schema: schema, MCP: *c.MCP})

	return nil
}

func (w *answerWriter) addAnswerTo(tool *toolView, answer *controllers.Shape) *toolView {
	if answer == nil {
		return tool
	}

	tool.Conversion = w.convert("answer", *answer)
	tool.Answer = answer.Rust(func(name string) string {
		t, _ := w.program.Type(name)

		return "crate::types::" + t.Snake + "::" + name
	})

	if answer.Kind == controllers.List {
		tool.Conversion = `record([("items", ` + tool.Conversion + `)])`
	}

	return tool
}

func (w *answerWriter) add(name string) {
	for _, other := range w.written {
		if other.Name == name {
			return
		}
	}

	t, _ := w.program.Type(name)
	at := len(w.written)
	w.written = append(w.written, answerView{Type: t})

	for _, choice := range t.Choices {
		w.add(choice.Type)
	}

	for _, f := range t.Fields {
		field := answerField{Name: f.Name, Value: w.convert("value."+f.Ident, f.Shape)}
		if f.Secret {
			field.Value = "plain(" + configgen.Quote(hiddenSecret) + ")"
		}

		w.written[at].Fields = append(w.written[at].Fields, field)
	}
}

func (w *answerWriter) convert(value string, shape controllers.Shape) string {
	if name := w.nameOfTheFunction(shape); name != "" {
		return name + "(" + value + ")"
	}

	if shape.Item == nil {
		return "plain(" + value + ".as_str())"
	}

	function := w.nameOfTheFunction(*shape.Item)
	if function == "" {
		function = "|value| " + w.convert("value", *shape.Item)
	}

	return string(shape.Kind) + "(" + value + ", " + function + ")"
}

func (w *answerWriter) nameOfTheFunction(shape controllers.Shape) string {
	switch shape.Kind {
	case controllers.List, controllers.Map, controllers.Optional:
		return ""
	case controllers.Number:
		return "number"
	case controllers.Named:
		t, _ := w.program.Type(shape.Type)
		if t.IsEnum() {
			return ""
		}

		w.add(shape.Type)

		return "answer_of_" + t.Snake
	default:
		return "plain"
	}
}

var _ = template.Must(templates.Parse(`
{{- define "tools" -}}
{{ .Header }}

use std::collections::{BTreeMap, HashMap};
use std::io::{BufRead, Read, Write};
use std::panic::{catch_unwind, AssertUnwindSafe};
use std::sync::{Arc, Mutex, PoisonError};
use std::thread::Scope;

use serde_json::{json, Map, Number, Value};

use super::zz_generated_program::Program;

pub type Answer = Result<Value, String>;
pub type Ended = Result<Value, Failed>;
pub type Call = fn(&[String]) -> Ended;

pub struct Failed {
    pub text: String,
    pub answer: Option<Value>,
}

impl From<String> for Failed {
    fn from(text: String) -> Self {
        Self { text, answer: None }
    }
}

const NEW_VERSION: &str = "2026-07-28";
const OLD_VERSIONS: [&str; 4] = ["2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"];

const LONGEST_LINE: u64 = 16 * 1024 * 1024;

const KEY_OF_THE_VERSION: &str = "io.modelcontextprotocol/protocolVersion";
const KEY_OF_THE_CAPABILITIES: &str = "io.modelcontextprotocol/clientCapabilities";
const KEY_OF_THE_SERVER: &str = "io.modelcontextprotocol/serverInfo";

const NO_JSON: i64 = -32700;
const INVALID_REQUEST: i64 = -32600;
const UNKNOWN_METHOD: i64 = -32601;
const INVALID_PARAMETERS: i64 = -32602;
const INTERNAL_ERROR: i64 = -32603;
const UNKNOWN_VERSION: i64 = -32022;

pub struct Tool {
    name: &'static str,
    description: &'static str,
    input: &'static str,
    hints: &'static str,
    call: Call,
}
{{ range .Tools }}
pub fn tool_of_{{ .Snake }}(call: Call) -> Tool {
    Tool {
        name: {{ quote .Name }},
        description: {{ quote .Description }},
        input: {{ quote .Schema }},
        hints: r#"{"destructiveHint":{{ .MCP.IsDestructive }},"idempotentHint":{{ .MCP.IsIdempotent }},"openWorldHint":{{ .MCP.IsOpenWorld }},"readOnlyHint":{{ .MCP.ReadOnly }}}"#,
        call,
    }
}
{{ end }}
struct Refusal {
    code: i64,
    message: String,
    data: Value,
}

struct Question {
    id: Value,
    method: String,
    parameters: Value,
}

enum Message {
    Question(Question),
    Cancellation(Value),
    Ignored,
}

struct Server<'a, Run: Fn(Call, &[String]) -> Ended + Sync> {
    program: &'static Program,
    tools: &'a [Tool],
    general: &'a [String],
    run: Run,
    is_wanted: Mutex<HashMap<String, bool>>,
    output: Output,
}

struct Output {
    name: &'static str,
    stdout: Mutex<std::io::Stdout>,
}

struct Answers<'a> {
    output: &'a Output,
    list: Option<Mutex<Vec<Value>>>,
}

pub fn serve(
    program: &'static Program,
    tools: &[Tool],
    general: &[String],
    run: impl Fn(Call, &[String]) -> Ended + Sync,
) -> std::io::Result<()> {
    let server = Server {
        program,
        tools,
        general,
        run,
        is_wanted: Mutex::default(),
        output: Output {
            name: program.name,
            stdout: Mutex::new(std::io::stdout()),
        },
    };
    let mut input = std::io::stdin().lock();
    let mut is_greeted = false;

    std::thread::scope(|scope| loop {
        let mut line = Vec::new();
        input.by_ref().take(LONGEST_LINE).read_until(b'\n', &mut line)?;

        if line.is_empty() {
            return Ok(());
        }

        if line.len() as u64 == LONGEST_LINE && !line.ends_with(b"\n") {
            return Err(std::io::Error::other(format!("a line of the agent has more than {LONGEST_LINE} bytes")));
        }

        if line.trim_ascii().is_empty() {
            continue;
        }

        let answers = |list| {
            Arc::new(Answers {
                output: &server.output,
                list,
            })
        };

        match serde_json::from_slice(&line) {
            Ok(Value::Array(messages)) if !messages.is_empty() => {
                let answers = answers(Some(Mutex::default()));

                for message in &messages {
                    server.receive(scope, message, &answers, &mut is_greeted);
                }
            }
            Ok(message) => server.receive(scope, &message, &answers(None), &mut is_greeted),
            Err(error) => answers(None).refuse(&Value::Null, refusal(NO_JSON, format!("the line is no JSON: {error}"))),
        }
    })
}

impl Output {
    fn write(&self, answer: &Value) {
        let mut stdout = locked(&self.stdout);

        let written = writeln!(stdout, "{answer}").and_then(|()| stdout.flush());

        if let Err(error) = written {
            eprintln!("{}: writing an answer for the agent: {error}", self.name);
        }
    }
}

impl Answers<'_> {
    fn add(&self, answer: Value) {
        match &self.list {
            Some(list) => locked(list).push(answer),
            None => self.output.write(&answer),
        }
    }

    fn refuse(&self, id: &Value, refusal: Refusal) {
        let mut answer = json!({"jsonrpc": "2.0", "error": {"code": refusal.code, "message": refusal.message}});

        if !id.is_null() {
            answer["id"] = id.clone();
        }

        if !refusal.data.is_null() {
            answer["error"]["data"] = refusal.data;
        }

        self.add(answer);
    }
}

impl Drop for Answers<'_> {
    fn drop(&mut self) {
        let answers = self.list.take().map(|list| list.into_inner().unwrap_or_else(PoisonError::into_inner));

        if let Some(answers) = answers.filter(|answers| !answers.is_empty()) {
            self.output.write(&Value::Array(answers));
        }
    }
}

impl<Run: Fn(Call, &[String]) -> Ended + Sync> Server<'_, Run> {
    fn receive<'scope, 'env>(
        &'env self,
        scope: &'scope Scope<'scope, 'env>,
        message: &Value,
        answers: &Arc<Answers<'env>>,
        is_greeted: &mut bool,
    ) {
        let question = match message_of(message) {
            Ok(Message::Question(question)) => question,
            Ok(Message::Cancellation(id)) => return self.cancel(&id),
            Ok(Message::Ignored) => return,
            Err((id, refusal)) => return answers.refuse(&id, refusal),
        };

        let is_new = match speaks_the_new_version(&question.parameters) {
            Ok(is_new) => is_new,
            Err(refusal) => return answers.refuse(&question.id, refusal),
        };

        *is_greeted |= question.method == "initialize" && !is_new;

        if question.method != "tools/call" || !(is_new || *is_greeted) {
            return match self.answer(&question, is_new, *is_greeted) {
                Ok(result) => self.reply(answers, &question.id, result, is_new),
                Err(refusal) => answers.refuse(&question.id, refusal),
            };
        }

        let id = question.id.clone();

        let started = self.tool_of(&question).and_then(|tool| {
            let answers = Arc::clone(answers);

            std::thread::Builder::new()
                .spawn_scoped(scope, move || self.call(tool, &question, &answers, is_new))
                .map_err(|error| {
                    self.finish(&id);
                    refusal(INTERNAL_ERROR, format!("starting a thread for the tool {}: {error}", tool.name))
                })
        });

        if let Err(refusal) = started {
            answers.refuse(&id, refusal);
        }
    }

    fn answer(&self, question: &Question, is_new: bool, is_greeted: bool) -> Result<Value, Refusal> {
        let method = question.method.as_str();

        match method {
            "server/discover" if is_new => {
                let versions: Vec<&str> = std::iter::once(NEW_VERSION).chain(OLD_VERSIONS).collect();

                Ok(json!({"supportedVersions": versions, "capabilities": {"tools": {}}, "ttlMs": 0, "cacheScope": "private"}))
            }
            "initialize" if !is_new => {
                let Some(wanted) = question.parameters["protocolVersion"].as_str() else {
                    return Err(refusal(INVALID_PARAMETERS, "initialize has no text protocolVersion"));
                };
                let version = OLD_VERSIONS.into_iter().find(|version| *version == wanted).unwrap_or(OLD_VERSIONS[0]);

                Ok(json!({"protocolVersion": version, "capabilities": {"tools": {}}, "serverInfo": self.about()}))
            }
            "ping" if !is_new => Ok(json!({})),
            "server/discover" | "initialize" | "ping" => Err(unknown(method)),
            _ if !is_new && !is_greeted => Err(refusal(
                INVALID_REQUEST,
                format!("{method:?} needs a question initialize before it, or the key {KEY_OF_THE_VERSION} in _meta"),
            )),
            "tools/list" if ![Value::Null, json!("")].contains(&question.parameters["cursor"]) => {
                Err(refusal(INVALID_PARAMETERS, "the cursor is unknown, all tools are in the first answer"))
            }
            "tools/list" => {
                let mut list = json!({"tools": self.tools.iter().map(Tool::shown).collect::<Vec<Value>>()});

                if is_new {
                    list["ttlMs"] = json!(0);
                    list["cacheScope"] = json!("private");
                }

                Ok(list)
            }
            _ => Err(unknown(method)),
        }
    }

    fn about(&self) -> Value {
        json!({"name": self.program.name, "version": self.program.version})
    }

    fn tool_of(&self, question: &Question) -> Result<&Tool, Refusal> {
        let name = &question.parameters["name"];

        let tool = self
            .tools
            .iter()
            .find(|tool| name == tool.name)
            .ok_or_else(|| refusal(INVALID_PARAMETERS, format!("unknown tool {name}")))?;

        let mut is_wanted = locked(&self.is_wanted);

        if is_wanted.contains_key(&question.id.to_string()) {
            return Err(refusal(INVALID_REQUEST, format!("the id {} belongs to a call that still runs", question.id)));
        }

        is_wanted.insert(question.id.to_string(), true);

        Ok(tool)
    }

    fn call(&self, tool: &Tool, question: &Question, answers: &Answers, is_new: bool) {
        let answered = catch_unwind(AssertUnwindSafe(|| {
            let mut arguments = self.general.to_vec();
            arguments.extend(
                arguments_of(tool.input, &question.parameters["arguments"])
                    .map_err(|reason| format!("reading the input of {}: {reason}", tool.name))?,
            );

            (self.run)(tool.call, &arguments)
        }));

        if !self.finish(&question.id) {
            return;
        }

        let text = |text: String| json!([{"type": "text", "text": text}]);

        match answered {
            Ok(Ok(answer)) => {
                let result = json!({"content": text(answer.to_string()), "structuredContent": answer});
                self.reply(answers, &question.id, result, is_new);
            }
            Ok(Err(failed)) => {
                let mut result = json!({"content": text(failed.text), "isError": true});

                if let Some(answer) = failed.answer {
                    result["structuredContent"] = answer;
                }

                self.reply(answers, &question.id, result, is_new);
            }
            Err(_) => answers.refuse(&question.id, refusal(INTERNAL_ERROR, format!("the tool {} stopped with a panic", tool.name))),
        }
    }

    fn cancel(&self, id: &Value) {
        if let Some(is_wanted) = locked(&self.is_wanted).get_mut(&id.to_string()) {
            *is_wanted = false;
        }
    }

    fn finish(&self, id: &Value) -> bool {
        locked(&self.is_wanted).remove(&id.to_string()).unwrap_or_default()
    }

    fn reply(&self, answers: &Answers, id: &Value, mut result: Value, is_new: bool) {
        if is_new {
            result["resultType"] = json!("complete");
            result["_meta"] = json!({KEY_OF_THE_SERVER: self.about()});
        }

        answers.add(json!({"jsonrpc": "2.0", "id": id, "result": result}));
    }
}

impl Tool {
    fn shown(&self) -> Value {
        json!({
            "name": self.name,
            "description": self.description,
            "inputSchema": read(self.input),
            "annotations": read(self.hints),
        })
    }
}

fn locked<T>(shared: &Mutex<T>) -> std::sync::MutexGuard<'_, T> {
    shared.lock().unwrap_or_else(PoisonError::into_inner)
}

fn read(json: &str) -> Value {
    serde_json::from_str(json).unwrap_or_default()
}

fn refusal(code: i64, message: impl Into<String>) -> Refusal {
    Refusal {
        code,
        message: message.into(),
        data: Value::Null,
    }
}

fn unknown(method: &str) -> Refusal {
    refusal(UNKNOWN_METHOD, format!("unknown method {method:?}"))
}

fn message_of(message: &Value) -> Result<Message, (Value, Refusal)> {
    let id = message.get("id").filter(|id| id.is_string() || id.is_i64() || id.is_u64());
    let invalid = |reason: &str| Err((id.cloned().unwrap_or_default(), refusal(INVALID_REQUEST, reason)));

    if message["jsonrpc"] != "2.0" {
        return invalid("the message is no object with jsonrpc 2.0");
    }

    match (message["method"].as_str(), message.get("id"), id) {
        (None, ..) if message.get("result").or(message.get("error")).is_some() => Ok(Message::Ignored),
        (None, ..) => invalid("the message has no method"),
        (Some("notifications/cancelled"), None, _) => Ok(Message::Cancellation(message["params"]["requestId"].clone())),
        (Some(_), None, _) => Ok(Message::Ignored),
        (Some(_), _, None) => invalid("the id is not a text or an integer"),
        (Some(method), _, Some(id)) => Ok(Message::Question(Question {
            id: id.clone(),
            method: method.to_string(),
            parameters: message["params"].clone(),
        })),
    }
}

fn speaks_the_new_version(parameters: &Value) -> Result<bool, Refusal> {
    let about = &parameters["_meta"];

    match about[KEY_OF_THE_VERSION].as_str() {
        None | Some("") => Ok(false),
        Some(version) if OLD_VERSIONS.contains(&version) => Ok(false),
        Some(NEW_VERSION) if about[KEY_OF_THE_CAPABILITIES].is_object() => Ok(true),
        Some(NEW_VERSION) => Err(refusal(
            INVALID_PARAMETERS,
            format!("_meta has no object {KEY_OF_THE_CAPABILITIES}"),
        )),
        Some(version) => {
            let supported: Vec<&str> = std::iter::once(NEW_VERSION).chain(OLD_VERSIONS).collect();

            Err(Refusal {
                code: UNKNOWN_VERSION,
                message: format!("unsupported protocol version {version:?}"),
                data: json!({"supported": supported, "requested": version}),
            })
        }
    }
}

fn arguments_of(schema: &str, input: &Value) -> Result<Vec<String>, String> {
    let schema = read(schema);
    let known = schema["properties"].as_object().cloned().unwrap_or_default();
    let mut arguments = Vec::new();

    let given = match input {
        Value::Null => Map::new(),
        Value::Object(given) => given.clone(),
        _ => return Err("the input is no JSON object".to_string()),
    };

    for (name, value) in &given {
        let Some(parameter) = known.get(name) else {
            let names: Vec<&str> = known.keys().map(String::as_str).collect();

            return Err(format!("unknown parameter {name:?}, the parameters are [{}]", names.join(" ")));
        };
        let kind = parameter["type"].as_str().unwrap_or_default();

        let Some(mut values) = values_of(kind, value) else {
            return Err(format!("the parameter {name} takes a value of the type {kind}"));
        };

        if value.as_object().is_some_and(|entries| entries.keys().any(|name| name.contains('='))) {
            return Err(format!("the parameter {name} holds a name with the character =, and this character ends a name"));
        }

        if kind == "array" && matches!(&values[..], [only] if only.is_empty()) {
            return Err(format!("the parameter {name} holds an empty text"));
        }

        if values.is_empty() {
            values.push(String::new());
        }

        let flag = parameter["x-flag"].as_str().unwrap_or_default();
        arguments.extend(values.into_iter().map(|value| format!("--{flag}={value}")));
    }

    Ok(arguments)
}

{{- if .AnAgentForces }}

pub fn without_force(arguments: &[String]) -> (Vec<String>, bool) {
    let (forces, others): (Vec<_>, Vec<_>) = arguments.iter().cloned().partition(|word| word.starts_with("--force="));

    (others, forces.iter().any(|word| word == "--force=true"))
}
{{- end }}

fn values_of(kind: &str, value: &Value) -> Option<Vec<String>> {
    let text = |value: &Value| value.as_str().map(str::to_string);

    match (kind, value) {
        ("string", Value::String(text)) => Some(vec![text.clone()]),
        ("boolean", Value::Bool(choice)) => Some(vec![choice.to_string()]),
        ("integer" | "number", Value::Number(number)) => Some(vec![number.to_string()]),
        ("array", Value::Array(entries)) => entries.iter().map(text).collect(),
        ("object", Value::Object(entries)) => entries
            .iter()
            .map(|(name, value)| Some(format!("{name}={}", text(value)?)))
            .collect(),
        _ => None,
    }
}

pub(super) fn without_secrets(value: Value, hide: &dyn Fn(&str) -> String) -> Value {
    match value {
        Value::String(text) => Value::String(hide(&text)),
        Value::Number(number) => {
            let written = number.to_string();
            let shown = hide(&written);

            if shown == written {
                Value::Number(number)
            } else {
                Value::String(shown)
            }
        }
        Value::Array(entries) => entries.into_iter().map(|entry| without_secrets(entry, hide)).collect(),
        Value::Object(fields) => fields
            .into_iter()
            .map(|(name, value)| (hide(&name), without_secrets(value, hide)))
            .collect(),
        other => other,
    }
}

#[allow(dead_code)]
pub(super) fn record<const COUNT: usize>(fields: [(&str, Answer); COUNT]) -> Answer {
    fields.into_iter().map(|(name, value)| Ok((name.to_string(), value?))).collect()
}

#[allow(dead_code)]
fn plain(value: impl Into<Value>) -> Answer {
    Ok(value.into())
}

#[allow(dead_code)]
fn number(value: f64) -> Answer {
    Number::from_f64(value)
        .map(Value::Number)
        .ok_or_else(|| format!("writing the answer: JSON has no form for the number {value}"))
}

#[allow(dead_code)]
fn list<T>(values: Vec<T>, convert: impl Fn(T) -> Answer) -> Answer {
    values.into_iter().map(convert).collect()
}

#[allow(dead_code)]
fn map<T>(values: BTreeMap<String, T>, convert: impl Fn(T) -> Answer) -> Answer {
    values.into_iter().map(|(name, value)| Ok((name, convert(value)?))).collect()
}

#[allow(dead_code)]
fn optional<T>(value: Option<T>, convert: impl Fn(T) -> Answer) -> Answer {
    value.map_or(Ok(Value::Null), convert)
}
{{ range .Answers }}
fn answer_of_{{ .Snake }}(value: crate::types::{{ .Snake }}::{{ .Name }}) -> Answer {
{{- if .Choices }}
{{- $type := printf "crate::types::%s::%s" .Snake .Name }}
    match value {
{{- range .Choices }}
        {{ $type }}::{{ .Variant }}(chosen) => answer_of_{{ snake .Type }}(chosen),
{{- end }}
    }
{{- else }}
    record([
{{- range .Fields }}
        ({{ quote .Name }}, {{ .Value }}),
{{- end }}
    ])
{{- end }}
}
{{ end }}
{{- range .Tools }}{{ if .Answer }}
pub(super) fn answer_of_the_tool_{{ .Snake }}(answer: {{ .Answer }}) -> Answer {
    {{ .Conversion }}
}
{{ end }}{{ end -}}
{{ end -}}
`))
