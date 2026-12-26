async fn within<T, E>(
    limit: std::time::Duration,
    operation: &str,
    call: impl std::future::Future<Output = Result<T, E>>,
    ended: impl FnOnce(String) -> E,
) -> Result<T, E> {
    match tokio::time::timeout(limit, call).await {
        Ok(answer) => answer,
        Err(_) => {
            let message = format!("no answer came within the timeLimit of {limit:?}");
            eprintln!("calling {operation}: {message}");

            Err(ended(message))
        }
    }
}
