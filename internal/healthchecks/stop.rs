const STOP_LIMIT: std::time::Duration = std::time::Duration::from_secs(5);

fn stop_after_a_signal(log_unfinished_work: impl FnOnce() + Send + 'static) -> std::io::Result<tokio::sync::watch::Receiver<()>> {
    let (stop, stopped) = tokio::sync::watch::channel(());
    let (ready, prepared) = std::sync::mpsc::channel();

    std::thread::spawn(move || {
        let waiting = tokio::runtime::Builder::new_current_thread()
            .enable_all()
            .build()
            .and_then(|runtime| {
                let signal = runtime.block_on(async { stop_signal() })?;

                Ok((runtime, signal))
            });

        match waiting {
            Ok((runtime, signal)) => {
                let _ = ready.send(Ok(()));

                let ended = std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| {
                    runtime.block_on(signal);
                    let _ = stop.send(());
                    std::thread::sleep(STOP_LIMIT);
                    log_unfinished_work();
                }));

                std::process::exit(i32::from(ended.is_err()));
            }
            Err(error) => {
                let _ = ready.send(Err(error));
            }
        }
    });

    prepared.recv().map_err(std::io::Error::other)??;

    Ok(stopped)
}

#[cfg(unix)]
fn stop_signal() -> std::io::Result<impl std::future::Future<Output = ()>> {
    use tokio::signal::unix::{signal, SignalKind};

    let mut interrupt = signal(SignalKind::interrupt())?;
    let mut terminate = signal(SignalKind::terminate())?;

    Ok(async move {
        tokio::select! {
            _ = interrupt.recv() => {}
            _ = terminate.recv() => {}
        }
    })
}

#[cfg(windows)]
fn stop_signal() -> std::io::Result<impl std::future::Future<Output = ()>> {
    let mut interrupt = tokio::signal::windows::ctrl_c()?;

    Ok(async move {
        interrupt.recv().await;
    })
}
