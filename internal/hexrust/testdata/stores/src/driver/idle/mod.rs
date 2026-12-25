use std::sync::Arc;

use crate::controller::{FrontDeskController, KeeperController};

pub struct IdleDriver {
    pub front_desk: Arc<dyn FrontDeskController>,
    pub keeper: Arc<dyn KeeperController>,
}
