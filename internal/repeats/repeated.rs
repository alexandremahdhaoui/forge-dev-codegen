struct Failure<E> {
    error: E,
    may_pass: bool,
}

async fn repeated<Q, T, E, F>(
    pauses: &[std::time::Duration],
    request: Q,
    copy: impl Fn(&Q) -> Option<Q>,
    attempt: impl Fn(Q) -> F,
) -> Result<T, E>
where
    F: std::future::Future<Output = Result<T, Failure<E>>>,
{
    for pause in pauses {
        let Some(again) = copy(&request) else {
            break;
        };

        match attempt(again).await {
            Err(failure) if failure.may_pass => tokio::time::sleep(*pause).await,
            finished => return finished.map_err(|failure| failure.error),
        }
    }

    attempt(request).await.map_err(|failure| failure.error)
}
