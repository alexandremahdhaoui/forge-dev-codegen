use std::sync::Arc;

use crate::controller::{ClerkController, FrontDeskController, KeeperController};

pub struct IdleDriver {
    pub clerk: Arc<dyn ClerkController>,
    pub front_desk: Arc<dyn FrontDeskController>,
    pub keeper: Arc<dyn KeeperController>,
}
