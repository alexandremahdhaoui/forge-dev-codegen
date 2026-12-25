#![allow(clippy::disallowed_macros, clippy::disallowed_methods, clippy::disallowed_types)]

use std::future::{poll_fn, Future};
use std::panic::{catch_unwind, AssertUnwindSafe};
use std::sync::Arc;
use std::task::{Context, Poll, Waker};

use memo::types::injection::{current, wish_of, Carried, Wish};

fn wish_on_this_thread() -> Option<String> {
    current().map(|wish| wish.id.clone())
}

fn wish(id: &str) -> Option<Arc<Wish>> {
    let rule = r#"{"port": "MemoStore.put", "delay": "1s", "calls": "every"}"#;

    Some(wish_of(&format!(r#"{{"id": "{id}", "rules": [{rule}]}}"#)).expect("a wish"))
}

async fn request() -> (Option<String>, Option<String>) {
    let before = wish_on_this_thread();
    let mut waited = false;

    poll_fn(|_| if std::mem::replace(&mut waited, true) { Poll::Ready(()) } else { Poll::Pending }).await;

    (before, wish_on_this_thread())
}

fn main() {
    let mut context = Context::from_waker(Waker::noop());
    let mut requests = ["tea", "bread"].map(|id| Box::pin(Carried::new(wish(id), request())));

    for _ in 0..2 {
        for request in &mut requests {
            let answer = request.as_mut().poll(&mut context);

            println!("{answer:?}, after it {:?}", wish_on_this_thread());
        }
    }

    let mut broken = Box::pin(Carried::new(wish("broken"), async { panic!("a controller panics") }));
    let caught = catch_unwind(AssertUnwindSafe(|| broken.as_mut().poll(&mut context)));

    println!("panic {}, after it {:?}", caught.is_err(), wish_on_this_thread());
}
