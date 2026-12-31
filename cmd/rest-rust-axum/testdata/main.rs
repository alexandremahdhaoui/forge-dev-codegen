use std::collections::HashMap;

mod zz_generated_rest;

fn words(_: &HashMap<String, String>) -> (u16, String) {
    std::thread::sleep(std::time::Duration::from_secs(2));

    (200, "slow".to_string())
}

fn crash(_: &HashMap<String, String>) -> (u16, String) {
    panic!("the first line\n{}", "\"é".repeat(20_000));
}

fn find_word(params: &HashMap<String, String>) -> (u16, String) {
    if params["status"] == "a-large-text" {
        return (200, "a".repeat(32 << 20));
    }

    let status = params["status"].parse().expect("the reason of the crash");

    (status, "the status \"\\\n\u{1}ü🎉".to_string())
}

fn add_word(params: &HashMap<String, String>) -> (u16, String) {
    (find_word(params).0, String::new())
}

#[tokio::main]
async fn main() {
    zz_generated_rest::serve(zz_generated_rest::RESTHandlers { words, find_word, add_word, crash }).await;
}
