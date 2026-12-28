use std::sync::Arc;

use players::types::request_ids::{with_ids, RequestIds};

const SENT: &str = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00";

fn is_an_id(text: &str, length: usize) -> bool {
    text.len() == length
        && text.bytes().all(|byte| matches!(byte, b'0'..=b'9' | b'a'..=b'f'))
        && text.bytes().any(|byte| byte != b'0')
}

#[test]
fn a_request_keeps_the_trace_of_the_client_and_gets_its_own_ids() {
    let ids = RequestIds::after(Some(SENT));

    assert_eq!(ids.trace_id, "4bf92f3577b34da6a3ce929d0e0e4736");
    assert_eq!(ids.parent_span_id.as_deref(), Some("00f067aa0ba902b7"));
    assert_eq!(ids.trace_flags, "00");
    assert!(is_an_id(&ids.request_id, 16) && is_an_id(&ids.span_id, 16), "{ids:?}");
    assert_ne!(ids.request_id, ids.span_id);
    assert_ne!(ids.request_id, RequestIds::after(Some(SENT)).request_id);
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
        let ids = RequestIds::after(sent);

        assert!(is_an_id(&ids.trace_id, 32) && ids.trace_id != "4bf92f3577b34da6a3ce929d0e0e4736", "{sent:?} {ids:?}");
        assert_eq!(ids.parent_span_id, None, "{sent:?}");
        assert_eq!(ids.trace_flags, "01", "{sent:?}");
    }
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn each_request_sees_only_its_own_ids() {
    let requests: Vec<_> = (0..50)
        .map(|_| {
            let ids = Arc::new(RequestIds::after(None));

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
