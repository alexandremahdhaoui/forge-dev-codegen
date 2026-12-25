use std::cell::RefCell;

type Action = Box<dyn Fn(&str)>;

thread_local! {
    static ACTION: RefCell<Option<Action>> = const { RefCell::new(None) };
}

pub fn act_before(action: impl Fn(&str) + 'static) {
    ACTION.with(|held| *held.borrow_mut() = Some(Box::new(action)));
}

pub fn before(step: &str) -> Result<(), crate::interrupted::port::failure::Cause> {
    ACTION.with(|held| {
        if let Some(action) = &*held.borrow() {
            action(step);
        }
    });
    Ok(())
}
