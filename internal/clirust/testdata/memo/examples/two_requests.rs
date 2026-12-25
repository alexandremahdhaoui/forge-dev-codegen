#![allow(clippy::disallowed_macros, clippy::disallowed_methods, clippy::disallowed_types)]

use std::future::{poll_fn, Future};
use std::task::{Context, Poll, Waker};

use memo::types::injection::{current, wish_of, Carried};

fn wish_on_this_thread() -> Option<String> {
    current().map(|wish| wish.id.clone())
}

async fn request() -> (Option<String>, Option<String>) {
    let before = wish_on_this_thread();
    let mut waited = false;

    poll_fn(|_| if std::mem::replace(&mut waited, true) { Poll::Ready(()) } else { Poll::Pending }).await;

    (before, wish_on_this_thread())
}

fn main() {
    let mut requests = ["tea", "bread"].map(|id| {
        let rule = r#"{"port": "MemoStore.put", "delay": "1s", "calls": "every"}"#;
        let wish = wish_of(&format!(r#"{{"id": "{id}", "rules": [{rule}]}}"#)).expect("a wish");

        Box::pin(Carried::new(Some(wish), request()))
    });

    for _ in 0..2 {
        for request in &mut requests {
            let answer = request.as_mut().poll(&mut Context::from_waker(Waker::noop()));

            println!("{answer:?}, after it {:?}", wish_on_this_thread());
        }
    }
}
