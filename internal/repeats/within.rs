async fn within<T, E>(
    limit: std::time::Duration,
    free_places: Option<&tokio::sync::Semaphore>,
    operation: &str,
    call: impl std::future::Future<Output = Result<T, E>>,
    ended: impl FnOnce(String) -> E,
) -> Result<T, E> {
    let call_in_a_free_place = async {
        let _place = match free_places {
            Some(places) => places.acquire().await.ok(),
            None => None,
        };

        call.await
    };

    match tokio::time::timeout(limit, call_in_a_free_place).await {
        Ok(answer) => answer,
        Err(_) => {
            let message = format!("no answer came within the timeLimit of {limit:?}");
            eprintln!("calling {operation}: {message}");

            Err(ended(message))
        }
    }
}
