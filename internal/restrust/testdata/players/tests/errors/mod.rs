use serde_json::{json, Value};

pub fn wrong(mistakes: &[(&str, &str)]) -> (u16, Value) {
    let detail = match mistakes.len() {
        1 => "1 value of the request is wrong.".to_string(),
        count => format!("{count} values of the request are wrong."),
    };
    let errors = mistakes.iter().map(|(place, must)| mistake(place, must)).collect::<Vec<Value>>();

    (
        400,
        json!({ "type": "/errors/requestNotValid", "title": "Request not valid", "status": 400, "detail": detail, "errors": errors }),
    )
}

fn mistake(place: &str, must: &str) -> Value {
    let name = match place {
        "#" => "body".to_string(),
        _ => format!("value {}", place.trim_start_matches("#/")),
    };
    let error_type = match must {
        "is required" => "/errors/valueIsMissing",
        _ => "/errors/valueHasWrongForm",
    };
    let key = if place.starts_with('#') { "pointer" } else { "parameter" };

    json!({ "type": error_type, "detail": format!("The {name} {must}."), key: place })
}
