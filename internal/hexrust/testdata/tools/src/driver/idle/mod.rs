use std::sync::Arc;

use crate::controller::HelperController;

pub struct IdleDriver {
    pub helper: Arc<dyn HelperController>,
}
