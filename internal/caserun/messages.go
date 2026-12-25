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

package caserun

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"strconv"
	"time"
)

type object map[string]any

type position struct {
	Line      uint32 `json:"line"`
	Character uint32 `json:"character"`
}

type textRange struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`

	text []byte
}

type received struct {
	message message
	err     error
}

const messagesThatWait = 1024

var errOverdue = errors.New("the server sends no message in time")

func messagesOf(output io.Reader) <-chan received {
	messages := make(chan received, messagesThatWait)

	go func() {
		defer close(messages)

		for reader := bufio.NewReader(output); ; {
			m, err := messageOf(reader)
			if errors.Is(err, io.EOF) {
				return
			}

			messages <- received{message: m, err: err}

			if err != nil {
				return
			}
		}
	}()

	return messages
}

func messageOf(reader *bufio.Reader) (message, error) {
	header, err := textproto.NewReader(reader).ReadMIMEHeader()
	if err != nil {
		return message{}, fmt.Errorf("reading the server: %w", err)
	}

	length, err := strconv.ParseUint(header.Get("Content-Length"), 10, 31)
	if err != nil {
		return message{}, fmt.Errorf("the server sends a message without its length")
	}

	var text bytes.Buffer
	if _, err := io.CopyN(&text, reader, int64(length)); err != nil {
		return message{}, fmt.Errorf("the server ends inside of a message: %v", err)
	}

	m := message{text: text.Bytes()}
	if err := decodeWithTheSpellingOfTheKeys(m.text, &m); err != nil {
		return message{}, fmt.Errorf("the server sends a message that is no JSON: %w", err)
	}

	return m, nil
}

func (e *editor) next(deadline time.Time) (message, error) {
	select {
	case got, isOpen := <-e.output:
		if !isOpen {
			return message{}, fmt.Errorf("the server ended before the last step")
		}

		return got.message, got.err
	case <-time.After(time.Until(deadline)):
		return message{}, errOverdue
	}
}

func (e *editor) ask(method string, params, into any) error {
	e.requests++
	id := strconv.Itoa(e.requests)

	if err := e.send(object{"id": e.requests, "method": method, "params": params}); err != nil {
		return err
	}

	for deadline := time.Now().Add(e.StepLimit); ; {
		m, err := e.next(deadline)

		switch {
		case errors.Is(err, errOverdue):
			return fmt.Errorf("the server gives no answer to %s within %s", method, e.StepLimit)
		case err != nil:
			return err
		case m.Method != "" || string(m.ID) != id:
			if err := e.accept(m); err != nil {
				return err
			}
		case len(m.Error) > 0:
			return fmt.Errorf("the server refuses %s: %s", method, e.named(m.Error))
		case into == nil:
			return nil
		default:
			return understood(m.Result, into)
		}
	}
}

func understood(text json.RawMessage, into any) error {
	if err := decodeWithTheSpellingOfTheKeys(text, into); err != nil {
		return fmt.Errorf("the server sends %s, and the editor does not understand it: %w", text, err)
	}

	return nil
}

func (e *editor) notify(method string, params any) error {
	return e.send(object{"method": method, "params": params})
}

func (e *editor) send(m object) error {
	m["jsonrpc"] = "2.0"

	var text bytes.Buffer

	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(m); err != nil {
		return fmt.Errorf("writing the message for the server: %w", err)
	}

	if err := e.input.SetWriteDeadline(time.Now().Add(e.StepLimit)); err != nil {
		return fmt.Errorf("setting the time limit for the server: %w", err)
	}

	_, err := fmt.Fprintf(e.input, "Content-Length: %d\r\n\r\n%s", text.Len(), text.Bytes())

	switch {
	case errors.Is(err, os.ErrDeadlineExceeded):
		return fmt.Errorf("the server reads no message within %s", e.StepLimit)
	case err != nil:
		return fmt.Errorf("writing to the server: %w", err)
	default:
		return nil
	}
}

func (e *editor) accept(m message) error {
	switch m.Method {
	case "textDocument/publishDiagnostics":
		return e.keep(m)
	case "window/workDoneProgress/create":
		var params struct {
			Token json.RawMessage `json:"token"`
		}
		if err := understood(m.Params, &params); err != nil {
			return err
		}

		e.progress = string(params.Token)

		return e.send(object{"id": m.ID, "result": nil})
	case "$/progress":
		var params struct {
			Token json.RawMessage `json:"token"`
			Value struct {
				Kind string `json:"kind"`
			} `json:"value"`
		}
		if err := understood(m.Params, &params); err != nil {
			return err
		}

		if params.Value.Kind == "end" && e.progress == string(params.Token) {
			e.progress = ""
		}

		return nil
	case "window/showDocument":
		var params struct {
			URI       string    `json:"uri"`
			Selection textRange `json:"selection"`
		}
		if err := understood(m.Params, &params); err != nil {
			return err
		}

		target, err := e.target(params.URI, params.Selection)
		if err != nil {
			return err
		}

		e.shown = append(e.shown, "opens "+target)

		return e.send(object{"id": m.ID, "result": object{"success": true}})
	case "window/showMessage":
		var params struct {
			Message string `json:"message"`
		}
		if err := understood(m.Params, &params); err != nil {
			return err
		}

		e.shown = append(e.shown, "message "+string(e.named([]byte(params.Message))))

		return nil
	default:
		return fmt.Errorf("the server sends a message that no step expects: %s", e.named(m.text))
	}
}

func (e *editor) keep(m message) error {
	var params struct {
		URI         string `json:"uri"`
		Version     int    `json:"version"`
		Diagnostics []struct {
			Range   textRange `json:"range"`
			Code    string    `json:"code"`
			Message string    `json:"message"`
		} `json:"diagnostics"`
	}
	if err := understood(m.Params, &params); err != nil {
		return err
	}

	path, err := e.path(params.URI)
	if err != nil {
		return err
	}

	held := e.open[path]
	if held == nil {
		return fmt.Errorf("the server sends findings of %s, and no step opened this file", path)
	}

	found := report{version: params.Version, findings: []string{}}
	for _, finding := range params.Diagnostics {
		found.findings = append(found.findings, fmt.Sprintf("%s %s: %s", placeIn(held.text, finding.Range), finding.Code, e.named([]byte(finding.Message))))
	}

	held.report = &found

	return nil
}
