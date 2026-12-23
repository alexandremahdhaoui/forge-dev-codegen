use std::sync::Arc;

use demo_tui_rust::tui::controller::{BoardController, BoardControllerImpl, BoardControllerPorts};
use demo_tui_rust::tui::driver::tui_driver::{
    error_chain, TuiDriver, TuiDriverConfig, TuiDriverError,
};

#[tokio::main]
async fn main() {
    if let Err(error) = run().await {
        eprintln!("demo-tui-rust: {}", error_chain(&error));
        std::process::exit(1);
    }
}

async fn run() -> Result<(), TuiDriverError> {
    let controller: Arc<dyn BoardController + Send + Sync> =
        Arc::new(BoardControllerImpl::new(BoardControllerPorts {}));

    let mut driver = TuiDriver::new(TuiDriverConfig::default(), controller);

    driver.bind().await?;
    driver.announce()?;
    driver.serve().await
}
