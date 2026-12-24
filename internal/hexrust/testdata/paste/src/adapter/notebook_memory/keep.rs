use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;

pub fn keep(
    adapter: &NotebookMemory,
    title: &str,
    note: Option<String>,
    words: &[String],
    raw: &[u8],
    is_pinned: bool,
    stamp: i64,
) -> Result<(), Cause> {
    if words.len() > adapter.word_limit {
        let (limit, pen) = (adapter.word_limit, adapter.pen.display());

        return Err(Cause::new(format!("keeping more than {limit} words with {pen}")));
    }

    let mut page = page(adapter)?;
    page.title = title.to_string();
    page.note = note;
    page.words = words.to_vec();
    page.raw = raw.to_vec();
    page.is_pinned = is_pinned;
    page.stamp = stamp;

    Ok(())
}
