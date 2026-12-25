use std::collections::HashMap;

mod zz_generated_rest;

fn words(_: &HashMap<String, String>) -> (u16, String) {
    std::thread::sleep(std::time::Duration::from_secs(2));

    (200, "slow".to_string())
}

#[tokio::main]
async fn main() {
    zz_generated_rest::serve(zz_generated_rest::RESTHandlers { words }).await;
}
