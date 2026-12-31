// Copyright 2024 Alexandre Mahdhaoui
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

package wire

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	ModuleOfEvents = "event_stream"
	PathOfEvents   = "types::" + ModuleOfEvents + "::Events"

	ModuleOfFailures = "failures"
	PathOfFailures   = "types::" + ModuleOfFailures + "::Failures"

	ModuleOfRequestIDs = "request_ids"
	PathOfRequestIDs   = "crate::types::" + ModuleOfRequestIDs

	ModuleOfLogs = "logs"

	TraceHeader     = "traceparent"
	RequestIDHeader = "x-request-id"

	LongestQueueOfConnections = "65_535"

	Listen = `    async fn listen(&self) -> std::io::Result<tokio::net::TcpListener> {
        let mut failed = std::io::Error::new(std::io::ErrorKind::InvalidInput, "the name has no IP address");

        for address in tokio::net::lookup_host(&self.config.addr).await? {
            match Self::listen_at(address) {
                Ok(listener) => return Ok(listener),
                Err(error) => failed = error,
            }
        }

        Err(failed)
    }

    fn listen_at(address: std::net::SocketAddr) -> std::io::Result<tokio::net::TcpListener> {
        let socket = if address.is_ipv4() {
            tokio::net::TcpSocket::new_v4()?
        } else {
            tokio::net::TcpSocket::new_v6()?
        };

        socket.set_reuseaddr(std::env::consts::FAMILY == "unix")?;
        socket.bind(address)?;
        socket.listen(LONGEST_QUEUE_OF_CONNECTIONS)
    }`

	LogALoss = `fn log_a_loss(operation: &str, written: Result<(), ControllerError>) {
    if let Err(error) = written {
        eprintln!("{}", logs::error(format_args!("losing metrics or traces of {operation}: {error:?}")));
    }
}`

	LogTheEnd = `type LogTheEnd = Arc<dyn Fn() + Send + Sync>;`

	RunningRequest = LogTheEnd + `

type Running = Arc<std::sync::Mutex<Vec<(&'static str, LogTheEnd)>>>;

struct RunningRequest {
    log_the_end: LogTheEnd,
    running: Running,
}

impl RunningRequest {
    fn new(operation: &'static str, log_the_end: LogTheEnd, running: &Running) -> Self {
        running
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
            .push((operation, log_the_end.clone()));

        Self {
            log_the_end,
            running: running.clone(),
        }
    }
}

impl Drop for RunningRequest {
    fn drop(&mut self) {
        let mut running = self.running.lock().unwrap_or_else(std::sync::PoisonError::into_inner);

        if let Some(at) = running.iter().position(|(_, log_the_end)| Arc::ptr_eq(log_the_end, &self.log_the_end)) {
            running.swap_remove(at);
        }
    }
}`

	Accepting = `const PAUSE_AFTER_A_FAILED_ACCEPT: std::time::Duration = std::time::Duration::from_secs(1);

pub struct Accepting {
    listener: tokio::net::TcpListener,
    pause: Option<std::pin::Pin<Box<tokio::time::Sleep>>>,
}

impl Accepting {
    pub fn on(listener: tokio::net::TcpListener) -> Self {
        Self { listener, pause: None }
    }

    fn poll_accept(&mut self, context: &mut std::task::Context<'_>) -> std::task::Poll<(tokio::net::TcpStream, std::net::SocketAddr)> {
        use std::io::ErrorKind::{ConnectionAborted, ConnectionRefused, ConnectionReset};

        loop {
            if let Some(pause) = &mut self.pause {
                std::task::ready!(std::future::Future::poll(pause.as_mut(), context));
                self.pause = None;
            }

            match std::task::ready!(self.listener.poll_accept(context)) {
                Ok(accepted) => return std::task::Poll::Ready(accepted),
                Err(error) if matches!(error.kind(), ConnectionAborted | ConnectionRefused | ConnectionReset) => {}
                Err(error) => {
                    eprintln!("{}", crate::types::logs::error(format_args!("accepting no connection for {PAUSE_AFTER_A_FAILED_ACCEPT:?}: {error}")));
                    self.pause = Some(Box::pin(tokio::time::sleep(PAUSE_AFTER_A_FAILED_ACCEPT)));
                }
            }
        }
    }
}`

	Clients = `const pauseBetweenWrites = time.Second

type clients struct {
	net.Listener

	tooSlow string
	tooLong string

	longestWaitForAReader time.Duration
}

func (c clients) Accept() (net.Conn, error) {
	connection, err := c.Listener.Accept()
	if tcp, isTCP := connection.(*net.TCPConn); isTCP {
		return &client{TCPConn: tcp, clients: &c}, err
	}

	return connection, err
}

type client struct {
	*net.TCPConn

	clients   *clients
	isAwaited atomic.Bool
	isIdle    atomic.Bool
	hasAnEnd  atomic.Bool
}

func (c *client) SetWriteDeadline(end time.Time) error {
	c.hasAnEnd.Store(!end.IsZero())

	return c.TCPConn.SetWriteDeadline(end)
}

func (c *client) SetReadDeadline(end time.Time) error {
	isIdle := c.isIdle.Swap(false)
	c.isAwaited.Store(end.After(time.Now()) && !isIdle)

	return c.TCPConn.SetReadDeadline(end)
}

func (c *client) Read(into []byte) (int, error) {
	count, err := c.TCPConn.Read(into)
	if errors.Is(err, os.ErrDeadlineExceeded) && c.isAwaited.CompareAndSwap(true, false) {
		logs.Warnf(context.Background(), "%s", c.clients.tooSlow)
	}

	return count, err
}

func (c *client) Write(answer []byte) (int, error) {
	if bytes.HasPrefix(answer, []byte("HTTP/1.1 431 Request Header Fields Too Large\r\n")) {
		logs.Warnf(context.Background(), "%s", c.clients.tooLong)
	}

	limit := c.clients.longestWaitForAReader
	if limit == 0 || c.hasAnEnd.Load() {
		return c.TCPConn.Write(answer)
	}

	for sent, end := 0, time.Now().Add(limit); ; {
		if err := c.TCPConn.SetWriteDeadline(time.Now().Add(min(limit, pauseBetweenWrites))); err != nil {
			return sent, err
		}

		count, err := c.TCPConn.Write(answer[sent:])
		sent += count

		if count > 0 {
			end = time.Now().Add(limit)
		}

		if !errors.Is(err, os.ErrDeadlineExceeded) {
			return sent, err
		}

		if time.Now().After(end) {
			logs.Warnf(context.Background(), "ending a connection: the client did not read its answer within %s", limit)

			return sent, err
		}
	}
}`

	clientSuffix = "_client"
)

func IsClient(cellDir string) bool {
	absolute, err := filepath.Abs(cellDir)

	return err == nil && filepath.Base(filepath.Dir(absolute)) == filepath.Base(goldenpath.AdapterDirectory)
}

func (l Layout) RefuseCallsOfAClient() error {
	if l.Calls != nil {
		return InLayout(fmt.Errorf("reading layout: unknown key \"calls\", a client calls no controller"), "calls")
	}

	return nil
}

func (l Layout) Client() (string, error) {
	if err := l.RefuseCallsOfAClient(); err != nil {
		return "", err
	}

	base, named := strings.CutSuffix(l.Cell, clientSuffix)
	if !named || base == "" {
		return "", fmt.Errorf("the directory of a client is named after the program that the client calls, such as src/adapter/identity%s, not %s", clientSuffix, l.Cell)
	}

	return base, nil
}

func For(program controllers.Spec, messages map[string]Message) *Converter {
	return &Converter{Program: &program, Messages: messages, Path: func(name string) string {
		t, _ := program.Type(name)

		return "crate::types::" + t.Snake + "::" + name
	}}
}

func Mirror(messages map[string]Message, path func(string) string) *Converter {
	program := &controllers.Spec{}
	mirrored := map[string]Message{}

	for name, m := range messages {
		t := controllers.Type{Name: rustname.Pascal(name)}
		m.Fields = slices.Clone(m.Fields)

		for at := range m.Fields {
			shape := plain(m.Fields[at].Shape)
			m.Fields[at].Shape = shape
			t.Fields = append(t.Fields, controllers.Field{Name: m.Fields[at].Name, Ident: m.Fields[at].Ident, Shape: own(shape)})
		}

		mirrored[name] = m
		program.Types = append(program.Types, t)
	}

	return &Converter{Program: program, Messages: mirrored, Path: path}
}

func Own(s Shape) controllers.Shape { return own(plain(s)) }

func plain(s Shape) Shape {
	s.Values, s.Scalar = nil, ""

	if s.Item != nil {
		item := plain(*s.Item)
		s.Item = &item
	}

	return s
}

func own(s Shape) controllers.Shape {
	mirrored := controllers.Shape{Kind: s.Kind, Type: rustname.Pascal(s.Type)}

	if s.Item != nil {
		item := own(*s.Item)
		mirrored.Item = &item
	}

	if s.Missing {
		return controllers.Shape{Kind: controllers.Optional, Item: &mirrored}
	}

	return mirrored
}

func (c *Converter) Argument(sources []Source, call BoundCall, fault func(place string) string) (string, error) {
	if call.Method.Input != "" {
		fields, err := c.Input(sources, call.Method.Input, call.Request, fault)

		return Literal(c.Path(call.Method.Input), fields), err
	}

	if len(sources) > 0 {
		return "", fmt.Errorf("the request carries %s, and the method takes no input", sources[0].Place)
	}

	if len(call.Request) > 0 {
		return "", refusal.At(fmt.Errorf("request maps a field, and the method takes no input"), "request")
	}

	return "", nil
}

func (b BoundCall) RefuseReply(because string) error {
	if len(b.Reply) == 0 {
		return nil
	}

	return refusal.At(fmt.Errorf("reply maps a field, and %s, remove reply", because), "reply")
}

func (c *Converter) Answer(expr string, answer controllers.Shape, reply map[string]string, message string, fault func(place string) string) (string, error) {
	if answer.Kind == controllers.Boolean {
		return "", fmt.Errorf("the method answers boolean, and this driver needs an answer with fields, answer a name below types")
	}

	if answer.Kind == controllers.List {
		if len(reply) > 0 {
			return "", refusal.At(fmt.Errorf("reply maps a field, and the method answers a list"), "reply")
		}

		fields, err := c.OutputList(expr, *answer.Item, message, fault)

		return Literal(c.Messages[message].Rust, fields), err
	}

	if len(reply) > 0 {
		fields, err := c.Output(expr, answer.Type, message, reply, fault)

		return Literal(c.Messages[message].Rust, fields), err
	}

	code, fails, err := c.Whole(expr, answer.Type, message)
	if fails {
		code += ".map_err(" + fault(message) + ")?"
	}

	return code, err
}
