use std::collections::{HashMap, VecDeque};
use std::fmt::Write;
use std::sync::{Arc, Condvar, Mutex, MutexGuard, PoisonError};
use std::task::{Context, Poll, Wake, Waker};
use std::time::Duration;

const BYTES_BESIDE_THE_TEXT: usize = 128;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Behind(pub Option<u64>);

impl std::fmt::Display for Behind {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self.0 {
            None => formatter.write_str("an unknown number of events behind"),
            Some(1) => formatter.write_str("1 event behind"),
            Some(events) => write!(formatter, "{events} events behind"),
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum NoEvent {
    NotYet,
    Ended,
    Reset(Behind),
}

trait Source<T>: Send {
    fn next(&mut self, waker: &Waker) -> Result<T, NoEvent>;
    fn position(&self) -> Option<String>;
    fn continue_after(&mut self, position: &str);
}

pub struct Events<T>(Box<dyn Source<T>>);

impl<T> std::fmt::Debug for Events<T> {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.write_str("Events")
    }
}

impl<T: Send + 'static> Events<T> {
    pub fn channel() -> (EventSender<T>, Self) {
        let queue = Arc::new(Mutex::new(Queue {
            events: VecDeque::new(),
            reader: None,
            writer: None,
            is_written: true,
            is_read: true,
        }));

        (EventSender(queue.clone()), Self(Box::new(Received(queue))))
    }
}

impl<T> Events<T> {
    pub fn try_next(&mut self) -> Result<T, NoEvent> {
        self.0.next(Waker::noop())
    }

    pub fn next_within(&mut self, limit: Duration) -> Result<T, NoEvent> {
        let bell = Arc::new(Bell::default());
        let waker = Waker::from(bell.clone());

        loop {
            match self.0.next(&waker) {
                Err(NoEvent::NotYet) if bell.rings_within(limit) => {}
                found => return found,
            }
        }
    }

    pub fn poll_next(&mut self, context: &Context<'_>) -> Poll<Result<T, NoEvent>> {
        match self.0.next(context.waker()) {
            Err(NoEvent::NotYet) => Poll::Pending,
            found => Poll::Ready(found),
        }
    }

    pub fn position(&self) -> Option<String> {
        self.0.position()
    }

    pub fn continue_after(&mut self, position: &str) {
        self.0.continue_after(position);
    }
}

#[derive(Default)]
struct Bell {
    has_rung: Mutex<bool>,
    ring: Condvar,
}

impl Bell {
    fn rings_within(&self, limit: Duration) -> bool {
        let (mut has_rung, _) = self
            .ring
            .wait_timeout_while(locked(&self.has_rung), limit, |has_rung| !*has_rung)
            .unwrap_or_else(PoisonError::into_inner);

        std::mem::take(&mut *has_rung)
    }
}

impl Wake for Bell {
    fn wake(self: Arc<Self>) {
        *locked(&self.has_rung) = true;
        self.ring.notify_all();
    }
}

fn locked<T>(held: &Mutex<T>) -> MutexGuard<'_, T> {
    held.lock().unwrap_or_else(PoisonError::into_inner)
}

fn wake(waiting: Option<Waker>) {
    if let Some(waker) = waiting {
        waker.wake();
    }
}

struct Queue<T> {
    events: VecDeque<Result<T, NoEvent>>,
    reader: Option<Waker>,
    writer: Option<Waker>,
    is_written: bool,
    is_read: bool,
}

pub struct EventSender<T>(Arc<Mutex<Queue<T>>>);

impl<T> EventSender<T> {
    #[must_use = "false means that nobody reads this stream anymore"]
    pub fn send(&self, event: T) -> bool {
        self.add(Ok(event))
    }

    #[must_use = "false means that nobody reads this stream anymore"]
    pub fn reset(&self) -> bool {
        self.add(Err(NoEvent::Reset(Behind(None))))
    }

    pub async fn until_every_event_is_read(&self) {
        std::future::poll_fn(|context| {
            let mut queue = locked(&self.0);

            if queue.events.is_empty() || !queue.is_read {
                return Poll::Ready(());
            }

            queue.writer = Some(context.waker().clone());

            Poll::Pending
        })
        .await;
    }

    fn add(&self, event: Result<T, NoEvent>) -> bool {
        let mut queue = locked(&self.0);

        if !queue.is_read {
            return false;
        }

        queue.events.push_back(event);

        let reader = queue.reader.take();
        drop(queue);
        wake(reader);

        true
    }
}

impl<T> Drop for EventSender<T> {
    fn drop(&mut self) {
        let mut queue = locked(&self.0);
        queue.is_written = false;

        let reader = queue.reader.take();
        drop(queue);
        wake(reader);
    }
}

struct Received<T>(Arc<Mutex<Queue<T>>>);

impl<T: Send> Source<T> for Received<T> {
    fn next(&mut self, waker: &Waker) -> Result<T, NoEvent> {
        let mut queue = locked(&self.0);

        let Some(event) = queue.events.pop_front() else {
            if !queue.is_written {
                return Err(NoEvent::Ended);
            }

            queue.reader = Some(waker.clone());

            return Err(NoEvent::NotYet);
        };

        if queue.events.is_empty() {
            let writer = queue.writer.take();
            drop(queue);
            wake(writer);
        }

        event
    }

    fn position(&self) -> Option<String> {
        None
    }

    fn continue_after(&mut self, _position: &str) {}
}

impl<T> Drop for Received<T> {
    fn drop(&mut self) {
        let mut queue = locked(&self.0);
        queue.is_read = false;

        let unread = std::mem::take(&mut queue.events);
        let writer = queue.writer.take();
        drop(queue);
        drop(unread);
        wake(writer);
    }
}

pub struct EventList<T>(Arc<Mutex<List<T>>>);

struct List<T> {
    start: String,
    most_bytes: usize,
    bytes: usize,
    latest: u64,
    removed: u64,
    streams: u64,
    order: VecDeque<(Arc<str>, usize)>,
    keys: HashMap<Arc<str>, EventsOfAKey<T>>,
}

struct EventsOfAKey<T> {
    removed: u64,
    events: VecDeque<(u64, Arc<T>)>,
    streams: usize,
    waiting: HashMap<u64, Waker>,
}

struct LengthOfAText(usize);

impl Write for LengthOfAText {
    fn write_str(&mut self, part: &str) -> std::fmt::Result {
        self.0 += part.len();

        Ok(())
    }
}

pub fn bytes_of(size: &str) -> Option<usize> {
    let (digits, unit) = size.split_at(size.find(|letter: char| !letter.is_ascii_digit())?);
    let unit = match unit {
        "kB" => 1_000,
        "MB" => 1_000_000,
        "GB" => 1_000_000_000,
        "KiB" => 1 << 10,
        "MiB" => 1 << 20,
        "GiB" => 1 << 30,
        _ => return None,
    };

    digits.parse::<usize>().ok().filter(|number| *number > 0)?.checked_mul(unit)
}

impl<T> List<T> {
    fn of(&mut self, key: &Arc<str>) -> &mut EventsOfAKey<T> {
        let removed = self.removed;

        self.keys.entry(key.clone()).or_insert_with(|| EventsOfAKey {
            removed,
            events: VecDeque::new(),
            streams: 0,
            waiting: HashMap::new(),
        })
    }

    fn forget(&mut self, key: &str) {
        if self.keys.get(key).is_some_and(|held| held.streams == 0 && held.events.is_empty()) {
            self.keys.remove(key);
        }
    }

    fn remove_the_oldest(&mut self) {
        let Some((key, bytes)) = self.order.pop_front() else {
            return;
        };

        self.bytes -= bytes;
        self.removed += 1;

        if let Some(held) = self.keys.get_mut(&key) {
            held.events.pop_front();
            held.removed = self.removed;
        }

        self.forget(&key);
    }
}

impl<T: Clone + std::fmt::Debug + Send + Sync + 'static> EventList<T> {
    pub fn new(start: String, most_bytes: usize) -> Self {
        Self(Arc::new(Mutex::new(List {
            start,
            most_bytes,
            bytes: 0,
            latest: 0,
            removed: 0,
            streams: 0,
            order: VecDeque::new(),
            keys: HashMap::new(),
        })))
    }

    pub fn add(&self, key: &str, event: T) {
        let mut text = LengthOfAText(key.len() + BYTES_BESIDE_THE_TEXT);
        let _always_works = write!(text, "{event:?}");

        let key: Arc<str> = key.into();
        let mut list = locked(&self.0);
        list.latest += 1;
        list.bytes += text.0;
        list.order.push_back((key.clone(), text.0));

        let number = list.latest;
        let held = list.of(&key);
        held.events.push_back((number, Arc::new(event)));

        let waiting = std::mem::take(&mut held.waiting);

        while list.bytes > list.most_bytes {
            list.remove_the_oldest();
        }

        drop(list);

        for waker in waiting.into_values() {
            waker.wake();
        }
    }

    pub fn subscribe(&self, key: &str) -> Events<T> {
        let key: Arc<str> = key.into();
        let mut list = locked(&self.0);
        list.streams += 1;
        list.of(&key).streams += 1;

        Events(Box::new(Stream {
            list: self.0.clone(),
            key,
            number: list.streams,
            position: list.latest,
            is_lost: false,
        }))
    }
}

struct Stream<T> {
    list: Arc<Mutex<List<T>>>,
    key: Arc<str>,
    number: u64,
    position: u64,
    is_lost: bool,
}

impl<T: Clone + Send + Sync> Source<T> for Stream<T> {
    fn next(&mut self, waker: &Waker) -> Result<T, NoEvent> {
        let mut list = locked(&self.list);
        let latest = list.latest;
        let before = std::mem::replace(&mut self.position, latest);

        if std::mem::take(&mut self.is_lost) {
            return Err(NoEvent::Reset(Behind(None)));
        }

        let held = list.of(&self.key);

        if before < held.removed {
            return Err(NoEvent::Reset(Behind(Some(latest - before))));
        }

        let at = held.events.partition_point(|(number, _)| *number <= before);

        let Some((number, event)) = held.events.get(at) else {
            held.waiting.insert(self.number, waker.clone());

            return Err(NoEvent::NotYet);
        };

        self.position = *number;

        let event = event.clone();
        drop(list);

        Ok(T::clone(&event))
    }

    fn position(&self) -> Option<String> {
        Some(format!("{}-{}", locked(&self.list).start, self.position))
    }

    fn continue_after(&mut self, position: &str) {
        let list = locked(&self.list);

        let number = position
            .split_once('-')
            .filter(|(start, _)| *start == list.start)
            .and_then(|(_, number)| number.parse().ok())
            .filter(|number| *number <= list.latest);

        self.is_lost = number.is_none();
        self.position = number.unwrap_or(self.position);
    }
}

impl<T> Drop for Stream<T> {
    fn drop(&mut self) {
        let mut list = locked(&self.list);

        if let Some(held) = list.keys.get_mut(&self.key) {
            held.streams -= 1;
            held.waiting.remove(&self.number);
        }

        list.forget(&self.key);
    }
}
