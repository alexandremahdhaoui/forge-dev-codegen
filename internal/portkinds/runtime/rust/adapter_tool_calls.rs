{{ .Header }}

use std::io::{BufRead, BufReader, Read, Write};
use std::path::Path;
use std::process::{Child, ExitStatus, Stdio};
use std::sync::mpsc::{channel, Receiver, RecvTimeoutError, Sender};
use std::time::{Duration, Instant};

use rustix::process::{kill_process_group, waitid, Pid, Signal, WaitId, WaitIdOptions};
use serde::de::DeserializeOwned;
use serde_json::{json, Value};

use {{ .CratePath }}adapter::run_names::quoted_path;
use {{ .CratePath }}adapter::run_programs::{in_its_own_group, refuse_a_missing_program, Programs};
use {{ .CratePath }}port::failure::Cause;

const ARGUMENTS: [&str; 1] = ["--mcp"];
const PROTOCOL: &str = "2025-06-18";
const TIME_TO_END: Duration = Duration::from_secs(2);
const PAUSE: Duration = Duration::from_millis(1);
const LARGEST_ANSWER: usize = 10_000_000;
const LARGEST_QUOTE: usize = 2_000;

#[derive(Debug)]
pub enum Failure {
    NotStarted(Cause),
    NoTool(Cause),
    Refused(Cause),
    TooSlow(Cause),
    Ended(Cause),
    WrongAnswer(Cause),
}

pub struct Answer {
    tool: &'static str,
    result: Value,
}

pub fn call(program: &Path, tool: &'static str, input: Value, time_limit: Duration) -> Result<Answer, Failure> {
    let answer = answer_of(program, tool, input, time_limit);
    if let Err(Failure::TooSlow(cause)) = &answer {
        eprintln!("{}", crate::types::logs::warn(format_args!("calling the tool {tool} of {}: {cause}", quoted_path(program))));
    }
    answer
}

fn answer_of(program: &Path, tool: &'static str, input: Value, time_limit: Duration) -> Result<Answer, Failure> {
    let mut conversation = Conversation::start(program, time_limit)?;
    let server = conversation.greet()?;
    let answer = conversation.ask("tools/call", json!({"name": tool, "arguments": input}))?;
    let refusal = match answer.map(|result| (result["isError"].clone(), result)) {
        Ok((Value::Null | Value::Bool(false), result)) => return Ok(Answer { tool, result }),
        Ok((Value::Bool(true), result)) => reason_of(&result),
        Ok((other, result)) => return Err(Answer { tool, result }.wrong(format!("isError is {other}, and only true or false is right"))),
        Err(message) => message,
    };
    if conversation.lacks(tool) {
        let program = quoted_path(program);
        return Err(Failure::NoTool(Cause::new(format!("{server} has no tool {tool}, update {program}"))));
    }
    Err(Failure::Refused(Cause::new(start_of(&refusal, LARGEST_QUOTE))))
}

pub fn input_of<const COUNT: usize>(values: [Option<(&str, Value)>; COUNT]) -> Value {
    let values = values.into_iter().flatten();
    Value::Object(values.map(|(name, value)| (name.to_string(), value)).collect())
}

impl Answer {
    pub fn typed<T: DeserializeOwned>(self) -> Result<T, Failure> {
        let content = match &self.result["structuredContent"] {
            Value::Null => serde_json::from_str(&texts_of(&self.result)).unwrap_or_default(),
            content => content.clone(),
        };
        if !content.is_object() {
            return Err(self.wrong("it holds no structured content, and its text is no JSON object".to_string()));
        }
        let lines = format!("{content:#}");
        serde_json::from_str(&lines).map_err(|error| {
            let place = lines.lines().nth(error.line().saturating_sub(1)).unwrap_or_default();
            let reason = error.to_string();
            let reason = reason.rsplit_once(" at line ").map_or(reason.as_str(), |(reason, _)| reason);
            let place = match place.trim() {
                place if place.contains(char::is_alphanumeric) => format!(" at {}", beginning_of(place)),
                _ => String::new(),
            };
            self.wrong(format!("{}{place}", beginning_of(reason)))
        })
    }

    pub fn text(self) -> Result<String, Failure> {
        let parts = self.result["content"].as_array().map_or(&[][..], Vec::as_slice);
        let others = parts.iter().filter(|part| !part["text"].is_string()).count();
        match (parts.len(), others) {
            (0, _) => Err(self.wrong("it holds no text".to_string())),
            (_, 0) => Ok(texts_of(&self.result)),
            (all, others) => Err(self.wrong(format!("{others} of its {all} parts are no text"))),
        }
    }

    fn wrong(&self, reason: String) -> Failure {
        Failure::WrongAnswer(Cause::new(reason).during(format!("reading the answer of the tool {}", self.tool)))
    }
}

enum Line {
    Text(Vec<u8>),
    TooLarge,
}

struct Conversation<'a> {
    program: &'a Path,
    child: Option<Child>,
    questions: Option<Sender<Vec<u8>>>,
    lines: Receiver<Line>,
    last_words: Receiver<Vec<u8>>,
    time_limit: Duration,
    end: Instant,
    asked: u64,
}

impl<'a> Conversation<'a> {
    fn start(program: &'a Path, time_limit: Duration) -> Result<Self, Failure> {
        refuse_a_missing_program(program, None).map_err(Failure::NotStarted)?;
        let mut command = in_its_own_group(Programs::default().command(program, &ARGUMENTS).map_err(Failure::NotStarted)?);
        command.stdin(Stdio::piped()).stdout(Stdio::piped()).stderr(Stdio::piped());
        let mut child = command
            .spawn()
            .map_err(|error| Failure::NotStarted(Cause::of(format!("starting {}", quoted_path(program)), error)))?;
        let (sender, questions) = channel();
        send_questions(child.stdin.take(), questions);
        Ok(Self {
            program,
            questions: Some(sender),
            lines: lines_of(child.stdout.take()),
            last_words: last_words_of(child.stderr.take()),
            child: Some(child),
            time_limit,
            end: Instant::now() + time_limit,
            asked: 0,
        })
    }

    fn greet(&mut self) -> Result<String, Failure> {
        let client = json!({"name": env!("CARGO_PKG_NAME"), "version": env!("CARGO_PKG_VERSION")});
        let program = quoted_path(self.program);
        let greeting = json!({"protocolVersion": PROTOCOL, "capabilities": {}, "clientInfo": client});
        let answer = self.ask("initialize", greeting).map_err(|failure| match failure {
            Failure::Ended(cause) => Failure::NotStarted(cause.during(format!("starting {program}"))),
            other => other,
        })?;
        let answer = answer.map_err(|message| Failure::NotStarted(Cause::new(message).during(format!("starting {program}"))))?;
        self.send(&json!({"jsonrpc": "2.0", "method": "notifications/initialized"}));
        let name = |key: &str| answer["serverInfo"][key].as_str().unwrap_or_default().to_string();
        Ok(format!("{} {}", name("name"), name("version")).trim().to_string())
    }

    fn send(&self, message: &Value) {
        if let Some(questions) = &self.questions {
            let _ = questions.send(format!("{message}\n").into_bytes());
        }
    }

    fn ask(&mut self, method: &str, input: Value) -> Result<Result<Value, String>, Failure> {
        self.asked += 1;
        self.send(&json!({"jsonrpc": "2.0", "id": self.asked, "method": method, "params": input}));
        loop {
            let mut message = self.next_message()?;
            let is_about_an_unreadable_question = message["id"].is_null() && message["error"].is_object();
            if message["method"].is_string() {
                self.reply(&message);
            } else if message["id"] == json!(self.asked) || is_about_an_unreadable_question {
                return match (message["error"].take(), message["result"].take()) {
                    (Value::Null, result @ Value::Object(_)) => Ok(Ok(result)),
                    (Value::Null, other) => {
                        let (program, other) = (quoted_path(self.program), other.to_string());
                        let reason = format!("{program} answered {method} with {}, and an object is right", beginning_of(&other));
                        Err(Failure::WrongAnswer(Cause::new(reason)))
                    }
                    (error, _) => Ok(Err(error["message"].as_str().unwrap_or("the program gives no reason").to_string())),
                };
            }
        }
    }

    fn reply(&self, question: &Value) {
        let id = &question["id"];
        if question["method"] == "ping" {
            self.send(&json!({"jsonrpc": "2.0", "id": id, "result": {}}));
        } else if !id.is_null() {
            self.send(&json!({"jsonrpc": "2.0", "id": id, "error": {"code": -32601, "message": "this client answers only ping"}}));
        }
    }

    fn next_message(&mut self) -> Result<Value, Failure> {
        let program = quoted_path(self.program);
        let left = self.end.saturating_duration_since(Instant::now());
        let line = if left.is_zero() { Err(RecvTimeoutError::Timeout) } else { self.lines.recv_timeout(left) };
        let line = match line {
            Ok(Line::Text(line)) => line,
            Ok(Line::TooLarge) => {
                return Err(Failure::WrongAnswer(Cause::new(format!("the output of {program} is larger than {LARGEST_ANSWER} bytes"))));
            }
            Err(RecvTimeoutError::Timeout) => {
                return Err(Failure::TooSlow(Cause::new(format!("no answer came within the timeLimit of {:?}", self.time_limit))));
            }
            Err(RecvTimeoutError::Disconnected) => return Err(self.ended()),
        };
        match serde_json::from_slice::<Value>(&line) {
            Ok(message) if message["jsonrpc"] == "2.0" => Ok(message),
            _ => {
                let line = String::from_utf8_lossy(&line);
                let line = beginning_of(line.trim());
                Err(Failure::WrongAnswer(Cause::new(format!("{program} printed a line that is no message of MCP: {line}"))))
            }
        }
    }

    fn lacks(&mut self, tool: &str) -> bool {
        let Ok(Ok(list)) = self.ask("tools/list", json!({})) else {
            return false;
        };
        let tools = list["tools"].as_array();
        list["nextCursor"].is_null() && tools.is_some_and(|tools| tools.iter().all(|known| known["name"] != tool))
    }

    fn ended(&mut self) -> Failure {
        let program = quoted_path(self.program);
        let how = match self.stop() {
            Some(status) => format!("{program} ended with {status} before the answer"),
            None => format!("{program} closed its output before the answer"),
        };
        let words = self.last_words.recv_timeout(TIME_TO_END).unwrap_or_default();
        match String::from_utf8_lossy(&words).trim() {
            "" => Failure::Ended(Cause::new(how)),
            words => Failure::Ended(Cause::new(words).during(how)),
        }
    }

    fn stop(&mut self) -> Option<ExitStatus> {
        self.questions = None;
        let mut child = self.child.take()?;
        let group = Pid::from_child(&child);
        let end = Instant::now() + TIME_TO_END;
        let has_ended = || matches!(waitid(WaitId::Pid(group), WaitIdOptions::EXITED | WaitIdOptions::NOHANG | WaitIdOptions::NOWAIT), Ok(Some(_)));
        while !has_ended() && Instant::now() < end {
            std::thread::sleep(PAUSE);
        }
        let ended_alone = has_ended();
        let _ = kill_process_group(group, Signal::KILL);
        child.wait().ok().filter(|_| ended_alone)
    }
}

impl Drop for Conversation<'_> {
    fn drop(&mut self) {
        self.stop();
    }
}

fn send_questions(input: Option<impl Write + Send + 'static>, questions: Receiver<Vec<u8>>) {
    std::thread::spawn(move || {
        let Some(mut input) = input else { return };
        for question in questions {
            if input.write_all(&question).and_then(|()| input.flush()).is_err() {
                return;
            }
        }
    });
}

fn lines_of(output: Option<impl Read + Send + 'static>) -> Receiver<Line> {
    let (sender, lines) = channel();
    std::thread::spawn(move || {
        let Some(output) = output else { return };
        let mut output = BufReader::new(output.take(LARGEST_ANSWER as u64 + 1));
        let mut size = 0;
        loop {
            let mut line = Vec::new();
            let read = output.read_until(b'\n', &mut line).unwrap_or_default();
            size += read;
            if size > LARGEST_ANSWER {
                let _ = sender.send(Line::TooLarge);
                return;
            }
            let is_empty = line.trim_ascii().is_empty();
            if read == 0 || (!is_empty && sender.send(Line::Text(line)).is_err()) {
                return;
            }
        }
    });
    lines
}

fn last_words_of(output: Option<impl Read + Send + 'static>) -> Receiver<Vec<u8>> {
    let (sender, words) = channel();
    std::thread::spawn(move || {
        let mut kept = Vec::new();
        let mut part = [0; 4096];
        if let Some(mut output) = output {
            while let Ok(size @ 1..) = output.read(&mut part) {
                kept.extend_from_slice(&part[..size]);
                kept.drain(..kept.len().saturating_sub(LARGEST_QUOTE));
            }
        }
        let _ = sender.send(kept);
    });
    words
}

fn texts_of(result: &Value) -> String {
    let parts = result["content"].as_array().into_iter().flatten();
    parts.filter_map(|part| part["text"].as_str()).collect::<Vec<_>>().join("\n")
}

fn reason_of(result: &Value) -> String {
    match (texts_of(result), &result["structuredContent"]) {
        (text, _) if !text.is_empty() => text,
        (_, Value::Null) => "the program gives no reason".to_string(),
        (_, content) => content.to_string(),
    }
}

fn beginning_of(text: &str) -> &str {
    start_of(text, LARGEST_QUOTE / 10)
}

fn start_of(text: &str, letters: usize) -> &str {
    let end = text.char_indices().nth(letters).map_or(text.len(), |(end, _)| end);
    &text[..end]
}
