use crate::port::formatter::{Formatter, FormatterError};
use crate::types::formatting::Data;

pub struct JsonFormatter;

impl Formatter for JsonFormatter {
    fn text(&self, data: &Data) -> Result<String, FormatterError> {
        if !has_only_finite_numbers(data) {
            return Err(FormatterError("writing JSON: JSON has no form for an infinite number and for NaN".to_string()));
        }

        serde_json::to_string_pretty(data).map_err(|error| FormatterError(format!("writing JSON: {error}")))
    }
}

fn has_only_finite_numbers(data: &Data) -> bool {
    match data {
        Data::Number(number) => number.is_finite(),
        Data::List(entries) => entries.iter().all(has_only_finite_numbers),
        Data::Record(fields) => fields.values().all(has_only_finite_numbers),
        _ => true,
    }
}
