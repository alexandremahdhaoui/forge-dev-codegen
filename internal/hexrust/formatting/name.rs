use crate::port::formatter::{Formatter, FormatterError};
use crate::types::formatting::Data;

pub struct NameFormatter;

impl Formatter for NameFormatter {
    fn text(&self, data: &Data) -> Result<String, FormatterError> {
        data.items().iter().map(line).collect()
    }
}

fn line(item: &Data) -> Result<String, FormatterError> {
    let Data::Record(fields) = item else {
        return Err(FormatterError("writing the names: an entry has no fields".to_string()));
    };

    match fields.get("name").and_then(Data::in_one_line) {
        Some(name) => Ok(name + "\n"),
        None => Err(FormatterError("writing the names: an entry has no name".to_string())),
    }
}
