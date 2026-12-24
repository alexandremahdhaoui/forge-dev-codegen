use std::sync::Arc;

use crate::controller::GreetingController;

mod menu;

pub struct TrayDriver {
    pub greeting_controller: Arc<dyn GreetingController + Send + Sync>,
}

impl TrayDriver {
    pub fn click(&self) -> String {
        self.greeting_controller.greet(menu::TITLE).text
    }
}
