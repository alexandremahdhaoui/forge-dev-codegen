use std::sync::Arc;

use crate::controller::KeeperController;

pub struct IdleDriver {
    pub keeper: Arc<dyn KeeperController>,
}
