#![allow(clippy::disallowed_macros, clippy::disallowed_methods, clippy::disallowed_types)]

use std::error::Error;
use std::io::Write;
use std::path::PathBuf;
use std::process::{Command, Stdio};
use std::time::{Duration, Instant};

use serde_json::{json, Value};
use tools::adapter::helper_program_system::{HelperProgramSystem, HelperProgramSystemConfig};
use tools::port::helper_program::{HelperProgram, HelperProgramError, LintInput, SayHelloInput};
use tools::types::level::Level;
use tools::types::lint_answer::LintAnswer;
use tools::types::place::Place;

const LIST: &str = r#"answer '{"tools":[{"name":"lint"},{"name":"say-hello"},{"name":"forget"}]}'"#;
const GREETING: &str = r#"answer '{"protocolVersion":"2025-06-18","capabilities":{},"serverInfo":{"name":"helper","version":"1.2"}}'"#;
const NOTHING_FOUND: &str = r#"answer '{"structuredContent":{"findings":[]},"isError":false}'"#;

struct Helper {
    directory: PathBuf,
}

impl Helper {
    fn named(name: &str) -> Self {
        let directory = std::env::temp_dir().join(format!("tools-{}-{name}", std::process::id()));
        std::fs::create_dir_all(&directory).unwrap();
        Self { directory }
    }

    fn write(&self, script: &str) {
        let mut shell = Command::new("/bin/sh")
            .args(["-c", "cat > \"$1\" && chmod +x \"$1\"", "sh"])
            .arg(self.path("helper"))
            .stdin(Stdio::piped())
            .spawn()
            .unwrap();
        shell.stdin.take().unwrap().write_all(script.as_bytes()).unwrap();
        assert!(shell.wait().unwrap().success());
    }

    fn that_runs(name: &str, call: &str) -> Self {
        Self::with(name, GREETING, call, LIST)
    }

    fn with(name: &str, greeting: &str, call: &str, list: &str) -> Self {
        let helper = Self::named(name);
        helper.write(&format!(
            r#"#!/bin/sh
[ "$1" = --mcp ] || exit 4
cd "$(dirname "$0")"
echo $$ > process
answer() {{ printf '{{"jsonrpc":"2.0","id":%s,"result":%s}}\n' "$id" "$1"; }}
refuse() {{ printf '{{"jsonrpc":"2.0","id":%s,"error":{{"code":-32602,"message":"%s"}}}}\n' "$id" "$1"; }}
while read -r line; do
  id=$(printf '%.40s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"method":"initialize"'*)
      {greeting}
      ;;
    *'"method":"notifications/initialized"'*)
      echo said > initialized
      ;;
    *'"method":"tools/call"'*)
      printf '%s' "$line" > question
      {call}
      ;;
    *'"method":"tools/list"'*)
      {list}
      ;;
  esac
done
"#
        ));
        helper
    }

    fn path(&self, name: &str) -> PathBuf {
        self.directory.join(name)
    }

    fn read(&self, name: &str) -> String {
        std::fs::read_to_string(self.path(name)).unwrap()
    }

    fn question(&self) -> Value {
        serde_json::from_str::<Value>(&self.read("question")).unwrap()["params"].take()
    }

    fn port(&self) -> HelperProgramSystem {
        self.port_within(Duration::from_secs(60))
    }

    fn port_within(&self, time_limit: Duration) -> HelperProgramSystem {
        HelperProgramSystem::new(HelperProgramSystemConfig { helper: self.path("helper"), time_limit })
    }

    fn lint(&self) -> Result<LintAnswer, HelperProgramError> {
        self.port().lint(document(None))
    }

    fn say(&self) -> Result<String, HelperProgramError> {
        let failed = Place { directory: "home".to_string(), levels: vec![Level::VeryLow] };
        self.port().say_hello(SayHelloInput { call: 3, failed, is_loud: true, names: vec!["ann".to_string()] })
    }

    fn is_running(&self, file: &str) -> bool {
        let status = format!("/proc/{}/status", self.read(file).trim());
        std::fs::read_to_string(status).is_ok_and(|status| !status.contains("State:\tZ"))
    }

    fn has_stopped(&self, file: &str) {
        let end = Instant::now() + Duration::from_secs(60);
        while self.is_running(file) {
            assert!(Instant::now() < end, "the process in {file} still runs");
            std::thread::sleep(Duration::from_millis(10));
        }
    }

    fn chain(&self, error: &dyn Error) -> String {
        let mut text = error.to_string();
        let mut source = error.source();
        while let Some(error) = source {
            text += &format!(": {error}");
            source = error.source();
        }
        text.replace(self.directory.to_str().unwrap(), "DIR")
    }
}

impl Drop for Helper {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.directory);
    }
}

fn document(text: Option<String>) -> LintInput {
    LintInput { path: "a.yaml".to_string(), text }
}

macro_rules! refuses {
    ($helper:expr, $answer:expr, $variant:ident, $want:expr) => {{
        let error = $answer.unwrap_err();
        let text = $helper.chain(&error);
        assert!(matches!(error, HelperProgramError::$variant { .. }), "{text} is no {}", stringify!($variant));
        assert_eq!(text, $want);
    }};
}

#[test]
fn a_structured_answer_becomes_the_declared_type() {
    let helper = Helper::that_runs(
        "structured",
        r#"answer '{"content":[],"later":1,"structuredContent":{"findings":[{"line":4,"level":"very-low","message":"wrong","new":true}]}}'"#,
    );
    let answer = helper.lint().unwrap();
    assert_eq!((answer.findings.len(), answer.warnings), (1, None));
    let finding = &answer.findings[0];
    assert_eq!((finding.line, finding.level, finding.end_column, finding.message.as_str()), (4, Level::VeryLow, None, "wrong"));
    assert_eq!(helper.question(), json!({"name": "lint", "arguments": {"path": "a.yaml"}}));
    assert_eq!(helper.read("initialized"), "said\n");
    helper.has_stopped("process");
}

#[test]
fn an_optional_input_is_sent_when_it_is_given() {
    let helper = Helper::that_runs("optional", NOTHING_FOUND);
    helper.port().lint(document(Some("a: 1\nb: é\"".to_string()))).unwrap();
    assert_eq!(helper.question()["arguments"], json!({"path": "a.yaml", "text": "a: 1\nb: é\""}));
}

#[test]
fn a_text_that_holds_json_becomes_the_declared_type() {
    let helper = Helper::that_runs("json", r#"answer '{"content":[{"type":"text","text":"{\"findings\":[],\"warnings\":[\"a\"]}"}]}'"#);
    assert_eq!(helper.lint().unwrap().warnings, Some(vec!["a".to_string()]));
}

#[test]
fn a_text_answer_joins_its_parts_and_each_input_keeps_its_type() {
    let helper = Helper::that_runs("text", r#"answer '{"content":[{"type":"text","text":"hello"},{"type":"text","text":"ann"}]}'"#);
    assert_eq!(helper.say().unwrap(), "hello\nann");
    let wanted = json!({"call": 3, "failed": {"directory": "home", "levels": ["very-low"]}, "isLoud": true, "names": ["ann"]});
    assert_eq!(helper.question(), json!({"name": "say-hello", "arguments": wanted}));
}

#[test]
fn a_tool_without_an_answer_only_succeeds() {
    let helper = Helper::that_runs("nothing", r#"answer '{"content":[]}'"#);
    helper.port().forget().unwrap();
    assert_eq!(helper.question(), json!({"name": "forget", "arguments": {}}));
}

#[test]
fn a_program_that_does_not_start_is_named() {
    let helper = Helper::named("start");
    let refusal = "calling the tool lint of DIR/helper: cannot run DIR/helper: file not found or not executable";
    refuses!(helper, helper.lint(), NotStarted, refusal);
    std::fs::write(helper.path("helper"), "text").unwrap();
    refuses!(helper, helper.lint(), NotStarted, refusal);
    let starting = "calling the tool lint of DIR/helper: starting DIR/helper: ";
    helper.write("#!/bin/sh\necho 'no license' >&2\nexit 3\n");
    refuses!(
        helper,
        helper.lint(),
        NotStarted,
        format!("{starting}DIR/helper ended with exit status: 3 before the answer: no license")
    );
    helper.write("#!/nowhere/sh\n");
    refuses!(helper, helper.lint(), NotStarted, format!("{starting}No such file or directory (os error 2)"));
    let helper = Helper::with("greeting", "refuse 'the protocol is too new'", "", "");
    refuses!(helper, helper.lint(), NotStarted, format!("{starting}the protocol is too new"));
}

#[test]
fn a_program_without_the_tool_is_too_old() {
    let list = r#"answer '{"tools":[{"name":"build"}]}'"#;
    let wanted = "calling the tool lint of DIR/helper: helper 1.2 has no tool lint, update DIR/helper";
    for (name, call) in [("old", "refuse 'unknown tool'"), ("older", r#"answer '{"content":[{"type":"text","text":"unknown"}],"isError":true}'"#)] {
        let helper = Helper::with(name, GREETING, call, list);
        refuses!(helper, helper.lint(), NoTool, wanted);
    }
}

#[test]
fn a_refusal_of_the_tool_gives_its_text() {
    for (name, call, wanted) in [
        ("words", r#"answer '{"content":[{"type":"text","text":"no project here"}],"isError":true}'"#, "no project here"),
        ("facts", r#"answer '{"content":[],"structuredContent":{"missing":"path"},"isError":true}'"#, r#"{"missing":"path"}"#),
        ("both", r#"answer '{"content":[{"type":"text","text":"no path"}],"structuredContent":{"findings":[]},"isError":true}'"#, "no path"),
        ("silent", r#"answer '{"content":[],"isError":true}'"#, "the program gives no reason"),
        ("protocol", "refuse 'path is missing'", "path is missing"),
        ("unreadable", r#"echo '{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"no JSON"}}'"#, "no JSON"),
    ] {
        let helper = Helper::that_runs(name, call);
        refuses!(helper, helper.lint(), Refused, format!("calling the tool lint of DIR/helper: {wanted}"));
    }
}

#[test]
fn a_program_that_ends_before_its_answer_gives_its_last_words() {
    for (name, call, wanted) in [
        ("crash", "echo 'line 3 is wrong' >&2; exit 3", "ended with exit status: 3 before the answer: line 3 is wrong"),
        ("quiet", "exit 0", "ended with exit status: 0 before the answer"),
        ("signal", "kill -9 $$", "ended with signal: 9 (SIGKILL) before the answer"),
        ("signal-without-a-name", "kill -34 $$", "ended with signal: 34 before the answer"),
        ("closed", "exec >&-; sleep 100 & echo $! > child; wait", "closed its output before the answer"),
        (
            "wrong-output",
            r#"answer '{"content":[]}' >&2; exit 0"#,
            r#"ended with exit status: 0 before the answer: {"jsonrpc":"2.0","id":2,"result":{"content":[]}}"#,
        ),
    ] {
        let helper = Helper::that_runs(name, call);
        refuses!(helper, helper.lint(), Ended, format!("calling the tool lint of DIR/helper: DIR/helper {wanted}"));
        helper.has_stopped("process");
        if name == "closed" {
            helper.has_stopped("child");
        }
    }
}

#[test]
fn the_last_words_have_a_limit() {
    let helper = Helper::that_runs("last-words", "head -c 300000 /dev/zero | tr '\\0' a >&2; echo end >&2; exit 1");
    let text = helper.chain(&helper.lint().unwrap_err());
    assert!(text.ends_with("aaend") && text.len() < 2200, "{} bytes", text.len());
}

#[test]
fn an_answer_that_does_not_fit_names_the_place() {
    let no_message = "DIR/helper printed a line that is no message of MCP: ";
    let reading = "reading the answer of the tool lint: ";
    let no_object = "it holds no structured content, and its text is no JSON object";
    for (name, call, wanted) in [
        ("log", "echo 'starting the tool'", format!("{no_message}starting the tool")),
        ("number", "echo 5", format!("{no_message}5")),
        ("missing", r#"answer '{"structuredContent":{"warnings":[]}}'"#, format!("{reading}missing field `findings`")),
        (
            "type",
            r#"answer '{"structuredContent":{"findings":[{"line":"four","level":"high","message":"a"}]}}'"#,
            format!("{reading}invalid type: string \"four\", expected i64 at \"line\": \"four\","),
        ),
        (
            "null",
            r#"answer '{"structuredContent":{"findings":null}}'"#,
            format!("{reading}invalid type: null, expected a sequence at \"findings\": null"),
        ),
        ("prose", r#"answer '{"content":[{"type":"text","text":"all good"}]}'"#, format!("{reading}{no_object}")),
        ("list", r#"answer '{"content":[{"type":"text","text":"[1]"}]}'"#, format!("{reading}{no_object}")),
    ] {
        let helper = Helper::that_runs(name, call);
        refuses!(helper, helper.lint(), WrongAnswer, format!("calling the tool lint of DIR/helper: {wanted}"));
        helper.has_stopped("process");
    }
    let reading = "calling the tool say-hello of DIR/helper: reading the answer of the tool say-hello: ";
    let helper = Helper::that_runs("picture", r#"answer '{"content":[{"type":"text","text":"a cat"},{"type":"image","data":"aGk="}]}'"#);
    refuses!(helper, helper.say(), WrongAnswer, format!("{reading}1 of its 2 parts are no text"));
    let helper = Helper::that_runs("empty", r#"answer '{"content":[]}'"#);
    refuses!(helper, helper.say(), WrongAnswer, format!("{reading}it holds no text"));
}

#[test]
fn a_broken_answer_is_no_success_of_a_tool_without_an_answer() {
    let calling = "calling the tool forget of DIR/helper: ";
    let bare = |result: &str| format!(r#"printf '{{"jsonrpc":"2.0","id":%s{result}}}\n' "$id""#);
    for (name, result, wanted) in [
        ("no-result", "", "DIR/helper answered tools/call with null, and an object is right"),
        ("text-result", r#","result":"done""#, "DIR/helper answered tools/call with \"done\", and an object is right"),
        (
            "text-error",
            r#","result":{"isError":"true"}"#,
            "reading the answer of the tool forget: isError is \"true\", and only true or false is right",
        ),
    ] {
        let helper = Helper::that_runs(name, &bare(result));
        refuses!(helper, helper.port().forget(), WrongAnswer, format!("{calling}{wanted}"));
    }
    let helper = Helper::with("no-greeting", &bare(r#","result":null"#), "", "");
    refuses!(helper, helper.port().forget(), WrongAnswer, format!("{calling}DIR/helper answered initialize with null, and an object is right"));
}

#[test]
fn a_refusal_has_a_limit_and_a_list_with_a_next_page_proves_nothing() {
    let next = r#"answer '{"tools":[],"nextCursor":"a"}'"#;
    let helper = Helper::with("next", GREETING, "refuse \"$(head -c 100000 /dev/zero | tr '\\0' a)\"", next);
    let error = helper.lint().unwrap_err();
    assert!(matches!(error, HelperProgramError::Refused { .. }), "{error:?}");
    assert!(helper.chain(&error).len() < 2200);
}

#[test]
fn an_output_that_is_too_large_is_refused() {
    let helper = Helper::that_runs("large", "exec head -c 20000000 /dev/zero");
    let wanted = "calling the tool lint of DIR/helper: the output of DIR/helper is larger than 10000000 bytes";
    refuses!(helper, helper.lint(), WrongAnswer, wanted);
    helper.has_stopped("process");
}

#[test]
fn an_answer_before_a_failure_counts() {
    let helper = Helper::that_runs("late-failure", &format!("{NOTHING_FOUND}; exit 3"));
    assert!(helper.lint().unwrap().findings.is_empty());
}

#[test]
fn a_program_that_does_not_end_is_stopped_with_its_children() {
    let call = format!("trap '' TERM HUP; sleep 100 & echo $! > child; {NOTHING_FOUND}; while true; do sleep 1; done");
    let helper = Helper::that_runs("stays", &call);
    let start = Instant::now();
    assert!(helper.lint().unwrap().findings.is_empty());
    assert!(start.elapsed() < Duration::from_secs(10), "{:?}", start.elapsed());
    helper.has_stopped("process");
    helper.has_stopped("child");
}

#[test]
fn a_program_gets_the_end_of_its_input_and_time_to_clean_up() {
    let helper = Helper::that_runs("cleans-up", &format!("trap 'sleep 0.3; echo done > cleaned' EXIT; {NOTHING_FOUND}"));
    helper.lint().unwrap();
    assert_eq!(helper.read("cleaned"), "done\n");
}

#[test]
fn a_program_that_ends_leaves_no_child() {
    let helper = Helper::that_runs("child", &format!("sleep 100 & echo $! > child; {NOTHING_FOUND}"));
    helper.lint().unwrap();
    helper.has_stopped("child");
}

#[test]
fn a_program_that_never_answers_is_stopped_after_the_limit() {
    let helper = Helper::that_runs("slow", "sleep 100 & echo $! > child; wait");
    let start = Instant::now();
    let wanted = "calling the tool lint of DIR/helper: no answer came within the timeLimit of 1.5s";
    let limit = Duration::from_millis(1500);
    refuses!(helper, helper.port_within(limit).lint(document(None)), TooSlow, wanted);
    assert!((limit..limit + Duration::from_secs(4)).contains(&start.elapsed()), "{:?}", start.elapsed());
    helper.has_stopped("process");
    helper.has_stopped("child");
}

#[test]
fn questions_and_news_of_the_program_do_not_disturb_the_answer() {
    let helper = Helper::that_runs(
        "questions",
        &format!(
            r#"echo '{{"jsonrpc":"2.0","id":"p","method":"ping"}}'
      echo '{{"jsonrpc":"2.0","id":7,"method":"roots/list"}}'
      echo '{{"jsonrpc":"2.0","method":"notifications/message","params":{{}}}}'
      echo
      echo '{{"jsonrpc":"2.0","id":1,"result":{{}}}}'
      read -r first; read -r second; printf '%s\n%s\n' "$first" "$second" > replies
      {NOTHING_FOUND}"#
        ),
    );
    helper.lint().unwrap();
    let replies: Vec<Value> = helper.read("replies").lines().map(|line| serde_json::from_str(line).unwrap()).collect();
    assert_eq!(replies[0], json!({"jsonrpc": "2.0", "id": "p", "result": {}}));
    assert_eq!((&replies[1]["id"], &replies[1]["error"]["code"]), (&json!(7), &json!(-32601)));
}

#[test]
fn a_large_input_and_a_program_that_prints_first_do_not_block_each_other() {
    let news = r#"for _ in $(seq 3000); do echo '{"jsonrpc":"2.0","method":"notifications/message","params":"a long text that fills the pipe"}'; done"#;
    let helper = Helper::with("large-input", &format!("{GREETING}\n      {news}"), NOTHING_FOUND, LIST);
    let text = "a".repeat(1_000_000);
    helper.port().lint(document(Some(text.clone()))).unwrap();
    assert_eq!(helper.question()["arguments"]["text"], json!(text));
}
