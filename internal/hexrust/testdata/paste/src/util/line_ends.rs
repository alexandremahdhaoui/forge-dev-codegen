pub fn with_unix_line_ends(text: &str) -> String {
    text.replace("\r\n", "\n")
}

#[cfg(test)]
mod tests {
    use super::with_unix_line_ends;

    #[test]
    fn a_windows_line_end_becomes_a_unix_line_end() {
        assert_eq!(with_unix_line_ends("one\r\ntwo\n"), "one\ntwo\n");
    }
}
