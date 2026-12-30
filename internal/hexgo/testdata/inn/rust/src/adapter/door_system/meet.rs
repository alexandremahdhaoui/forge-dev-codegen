use std::sync::atomic::Ordering;
use std::time::Duration;

use super::DoorSystem;
use crate::port::failure::Cause;

pub fn meet(adapter: &DoorSystem, party: i64) -> Result<(), Cause> {
    adapter.present.fetch_add(1, Ordering::SeqCst);

    for _ in 0..2_000 {
        if adapter.present.load(Ordering::SeqCst) >= party {
            return Ok(());
        }

        tokio::runtime::Handle::current().block_on(async { tokio::time::sleep(Duration::from_millis(1)).await });
    }

    adapter.present.fetch_sub(1, Ordering::SeqCst);

    Err(Cause::new("the guests did not meet".to_string()))
}
