// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package hexrust

import (
	"slices"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
)

func (w *writer) addEvents() error {
	if w.hasEvents {
		return nil
	}

	w.hasEvents = true

	return w.render(eventsTemplate, rustlayers.Types, wire.ModuleOfEvents, "events", map[string]any{"Header": header})
}

func hasAStream(c controllers.Controller) bool {
	return slices.ContainsFunc(c.Methods, func(m controllers.Method) bool { return m.Stream != "" })
}

var eventsTemplate = template.Must(template.New("events").Parse(`{{ .Header }}

use std::sync::mpsc::{channel, Receiver, RecvTimeoutError, Sender, TryRecvError};
use std::sync::{Arc, Mutex, PoisonError};
use std::task::{Context, Poll, Waker};
use std::time::Duration;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum NoEvent {
    NotYet,
    Ended,
}

#[derive(Debug, Default)]
struct Reader(Mutex<Option<Waker>>);

impl Reader {
    fn wait(&self, context: &Context<'_>) {
        *self.0.lock().unwrap_or_else(PoisonError::into_inner) = Some(context.waker().clone());
    }

    fn wake(&self) {
        let waiting = self.0.lock().unwrap_or_else(PoisonError::into_inner).take();

        if let Some(waker) = waiting {
            waker.wake();
        }
    }
}

pub struct EventSender<T> {
    events: Option<Sender<T>>,
    reader: Arc<Reader>,
}

impl<T> EventSender<T> {
    #[must_use = "false means that nobody reads this stream anymore"]
    pub fn send(&self, event: T) -> bool {
        let is_read = self.events.as_ref().is_some_and(|events| events.send(event).is_ok());
        self.reader.wake();

        is_read
    }
}

impl<T> Drop for EventSender<T> {
    fn drop(&mut self) {
        self.events = None;
        self.reader.wake();
    }
}

#[derive(Debug)]
pub struct Events<T> {
    events: Receiver<T>,
    reader: Arc<Reader>,
}

impl<T> Events<T> {
    pub fn channel() -> (EventSender<T>, Self) {
        let (sender, receiver) = channel();
        let reader = Arc::new(Reader::default());

        (
            EventSender {
                events: Some(sender),
                reader: reader.clone(),
            },
            Self {
                events: receiver,
                reader,
            },
        )
    }

    pub fn try_next(&self) -> Result<T, NoEvent> {
        self.events.try_recv().map_err(|error| match error {
            TryRecvError::Empty => NoEvent::NotYet,
            TryRecvError::Disconnected => NoEvent::Ended,
        })
    }

    pub fn next_within(&self, limit: Duration) -> Result<T, NoEvent> {
        self.events.recv_timeout(limit).map_err(|error| match error {
            RecvTimeoutError::Timeout => NoEvent::NotYet,
            RecvTimeoutError::Disconnected => NoEvent::Ended,
        })
    }

    pub fn poll_next(&mut self, context: &Context<'_>) -> Poll<Option<T>> {
        self.reader.wait(context);

        match self.try_next() {
            Ok(event) => Poll::Ready(Some(event)),
            Err(NoEvent::Ended) => Poll::Ready(None),
            Err(NoEvent::NotYet) => Poll::Pending,
        }
    }
}
`))
