#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::Arc;

use players::types::request_ids::{keep, with_ids, RequestIds};

const TRACE: &str = "4bf92f3577b34da6a3ce929d0e0e4736";

static LAST: AtomicU64 = AtomicU64::new(0);

fn number() -> u64 {
    LAST.fetch_add(2, Ordering::Relaxed)
}

fn is_an_id(text: &str, length: usize) -> bool {
    text.len() == length
        && text.bytes().all(|byte| matches!(byte, b'0'..=b'9' | b'a'..=b'f'))
        && text.bytes().any(|byte| byte != b'0')
}

#[test]
fn a_request_keeps_the_trace_of_the_client_and_gets_its_own_ids() {
    let sent = format!("00-{TRACE}-00f067aa0ba902b7-00");
    let ids = RequestIds::after(Some(&sent), number);

    assert_eq!(ids.trace_id, TRACE);
    assert_eq!(ids.parent_span_id.as_deref(), Some("00f067aa0ba902b7"));
    assert_eq!(ids.trace_flags, "00");
    assert!(is_an_id(&ids.request_id, 16) && is_an_id(&ids.span_id, 16), "{ids:?}");
    assert_eq!(ids.trace_parent(), format!("00-{TRACE}-{}-00", ids.span_id));
    assert_ne!(ids.request_id, ids.span_id);
    assert_ne!(ids.request_id, RequestIds::after(Some(&sent), number).request_id);
}

#[test]
fn a_header_with_a_mistake_starts_a_new_trace() {
    for sent in [
        None,
        Some(""),
        Some("a-b-c-d"),
        Some("00-00000000000000000000000000000000-00f067aa0ba902b7-01"),
        Some("00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01"),
        Some("00-4BF92F3577B34DA6A3CE929D0E0E4736-00f067aa0ba902b7-01"),
        Some("01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"),
        Some("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01-x"),
    ] {
        let ids = RequestIds::after(sent, number);

        assert!(is_an_id(&ids.trace_id, 32) && ids.trace_id != TRACE, "{sent:?} {ids:?}");
        assert_eq!(ids.parent_span_id, None, "{sent:?}");
        assert_eq!(ids.trace_flags, "01", "{sent:?}");
    }
}

#[test]
fn a_thread_that_works_for_two_requests_never_keeps_the_ids_of_the_first() {
    let [first, second] = [(); 2].map(|()| Some(Arc::new(RequestIds::after(None, number))));

    for ids in [&first, &second] {
        let kept = keep(ids.clone());
        assert_eq!(&RequestIds::current(), ids);

        drop(kept);
        assert_eq!(RequestIds::current(), None);
    }

    let _outer = keep(first.clone());
    drop(keep(second));
    assert_eq!(RequestIds::current(), first);
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn each_request_sees_only_its_own_ids() {
    let requests: Vec<_> = (0..50)
        .map(|_| {
            let ids = Arc::new(RequestIds::after(None, number));

            tokio::spawn(with_ids(Some(ids.clone()), async move {
                for _ in 0..20 {
                    tokio::task::yield_now().await;

                    assert_eq!(tokio::task::block_in_place(RequestIds::current), Some(ids.clone()));
                }
            }))
        })
        .collect();

    for request in requests {
        request.await.unwrap();
        assert_eq!(RequestIds::current(), None);
    }
}
