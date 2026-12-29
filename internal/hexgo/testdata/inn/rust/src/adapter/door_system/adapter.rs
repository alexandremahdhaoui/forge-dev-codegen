use std::sync::atomic::AtomicI64;

#[derive(Default)]
pub struct DoorSystem {
    pub(super) present: AtomicI64,
}
