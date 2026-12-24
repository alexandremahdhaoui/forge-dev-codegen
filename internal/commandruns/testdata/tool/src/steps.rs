use std::io::Read;
use std::sync::atomic::{AtomicUsize, Ordering};

use crate::port::failure::Cause;

static COUNT: AtomicUsize = AtomicUsize::new(0);

fn wanted(variable: &str) -> Option<usize> {
    std::env::var(variable).ok()?.parse().ok()
}

pub fn before(action: &str) -> Result<(), Cause> {
    let number = COUNT.fetch_add(1, Ordering::SeqCst) + 1;
    if std::env::var_os("TRACE").is_some() {
        eprintln!("step {number} {action}");
    }
    if wanted("STOP_AT") == Some(number) {
        println!("stopped before step {number} {action}");
        let mut rest = Vec::new();
        std::io::stdin()
            .read_to_end(&mut rest)
            .map_err(|error| Cause::of(format!("waiting at step {number}"), error))?;
    }
    if wanted("FAIL_AT") == Some(number) {
        return Err(Cause::new(format!("injected failure at step {number} {action}")));
    }
    Ok(())
}
