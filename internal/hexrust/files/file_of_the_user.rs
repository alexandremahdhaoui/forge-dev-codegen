use std::io::{Error, Read};

const STANDARD_INPUT: &str = "-";

pub fn refusal_of_the_standard_input(is_for_an_agent: bool, asks: bool) -> Option<&'static str> {
    match (is_for_an_agent, asks) {
        (true, _) => Some("the agent uses the standard input, give the path of a file"),
        (_, true) => Some("the question of this command needs the standard input too, start the command with --force"),
        _ => None,
    }
}

pub fn read(path: &str, refusal: Option<&'static str>) -> Result<(String, Vec<u8>), Error> {
    if path != STANDARD_INPUT {
        let content = std::fs::read(path).map_err(|error| cannot_read(path, &error.to_string()))?;

        return Ok((path.to_string(), content));
    }

    let name = "standard input";

    if let Some(refusal) = refusal {
        return Err(cannot_read(name, refusal));
    }

    let mut content = Vec::new();
    std::io::stdin()
        .read_to_end(&mut content)
        .map_err(|error| cannot_read(name, &error.to_string()))?;

    Ok((name.to_string(), content))
}

fn cannot_read(path: &str, reason: &str) -> Error {
    let reason = reason.split(" (os error ").next().unwrap_or_default();

    if path.contains(char::is_control) {
        return Error::other(format!("cannot read {path:?}: {reason}"));
    }

    Error::other(format!("cannot read {path}: {reason}"))
}
