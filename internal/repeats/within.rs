async fn within<T, E>(
    limit: std::time::Duration,
    free_places: Option<&(u32, tokio::sync::Semaphore)>,
    operation: &str,
    call: impl std::future::Future<Output = Result<T, E>>,
    ended: impl FnOnce(String) -> E,
) -> Result<T, E> {
    let started = std::time::Instant::now();
    let mut waited = limit;
    let call_in_a_free_place = async {
        let _place = match free_places {
            Some((_, places)) => places.acquire().await.ok(),
            None => None,
        };

        waited = started.elapsed().min(limit);
        call.await
    };

    match tokio::time::timeout(limit, call_in_a_free_place).await {
        Ok(answer) => answer,
        Err(_) => {
            let message = format!("no answer came within the timeLimit of {limit:?}");
            let tenths = waited.as_millis() / 100;

            let line = match free_places {
                Some((calls, _)) if tenths > 0 => crate::types::logs::warn(format_args!(
                    "calling {operation}: {message}. The call waited {}.{}s of this time for a free place, because maxConcurrentCalls is {calls}",
                    tenths / 10,
                    tenths % 10
                )),
                _ => crate::types::logs::warn(format_args!("calling {operation}: {message}")),
            };

            eprintln!("{line}");

            Err(ended(message))
        }
    }
}
