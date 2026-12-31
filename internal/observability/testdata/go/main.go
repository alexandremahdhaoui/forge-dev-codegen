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

package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"sync"
	"time"

	"example.org/sample/internal/adapter/observabilityadapter"
	"example.org/sample/internal/controller/observabilitycontroller"
	"example.org/sample/internal/types/observabilitytypes"
)

func at(milliseconds int64) time.Time {
	return time.UnixMilli(milliseconds).In(time.FixedZone("Berlin", 3600))
}

func attributes() observabilitytypes.Attributes {
	return observabilitytypes.Attributes{
		"operation":                 observabilitytypes.Text("checkOut"),
		"http.response.status_code": observabilitytypes.Integer(200),
		"text":                      observabilitytypes.Text("a \"b\"\n<ü> \u2028"),
	}
}

func duration(at time.Time, value float64) observabilitytypes.Measurement {
	return observabilitytypes.Measurement{
		Time:       at,
		Name:       "http.server.request.duration",
		Instrument: observabilitytypes.Histogram,
		Unit:       "s",
		Value:      value,
		Attributes: attributes(),
	}
}

func span(parent string, attributes observabilitytypes.Attributes) observabilitytypes.Span {
	return observabilitytypes.Span{
		StartedAt:    at(1766685600123),
		Duration:     48000250 * time.Nanosecond,
		Name:         "checkOut",
		TraceID:      "4bf92f3577b34da6a3ce929d0e0e4736",
		SpanID:       "00f067aa0ba902b7",
		ParentSpanID: parent,
		Attributes:   attributes,
	}
}

func values(ctx context.Context, port observabilityadapter.Observability) error {
	if err := port.Measure(ctx, duration(at(1766685600123), 0.048)); err != nil {
		return err
	}

	if err := port.Measure(ctx, observabilitytypes.Measurement{
		Time:       at(0),
		Name:       "http.server.active_requests",
		Instrument: observabilitytypes.UpDownCounter,
		Unit:       "{request}",
		Value:      -1,
	}); err != nil {
		return err
	}

	if err := port.Trace(ctx, span("", attributes())); err != nil {
		return err
	}

	return port.Trace(ctx, span("b7ad6b7169203331", nil))
}

func days(ctx context.Context, port observabilityadapter.Observability) error {
	for day := range int64(20000) {
		if err := port.Measure(ctx, duration(at(day*86400000+day*4321), 1)); err != nil {
			return err
		}
	}

	return nil
}

func parallel(ctx context.Context, port observabilityadapter.Observability) error {
	var workers sync.WaitGroup

	for range 8 {
		workers.Go(func() {
			for range 500 {
				if err := port.Measure(ctx, duration(at(0), 0.5)); err != nil {
					panic(err)
				}
			}
		})
	}

	workers.Wait()

	return nil
}

func request(operation, method, route string, status int) observabilitytypes.Request {
	return observabilitytypes.Request{
		StartedAt:    at(1766685600123),
		Duration:     48 * time.Millisecond,
		Operation:    operation,
		Method:       method,
		Route:        route,
		Status:       status,
		TraceID:      "4bf92f3577b34da6a3ce929d0e0e4736",
		SpanID:       "00f067aa0ba902b7",
		ParentSpanID: "b7ad6b7169203331",
	}
}

func requests(ctx context.Context, port observabilityadapter.Observability) error {
	controller := observabilitycontroller.New(observabilitycontroller.ControllerPorts{Observability: port})

	for _, one := range []observabilitytypes.Request{
		request("checkOut", "POST", "/stays/{id}/checkout", 200),
		request("", "a method of a client", "", 404),
		request("find", "GET", "/stays/{id}", 500),
		request("find", "GET", "/stays/{id}", 0),
	} {
		if err := controller.Record(ctx, one); err != nil {
			return err
		}
	}

	return nil
}

func activeRequests(ctx context.Context, port observabilityadapter.Observability) error {
	controller := observabilitycontroller.New(observabilitycontroller.ControllerPorts{Observability: port})
	request := func(method string) observabilitytypes.ActiveRequest {
		return observabilitytypes.ActiveRequest{Time: at(1766685600123), Operation: "find", Method: method}
	}

	return errors.Join(
		controller.Begin(ctx, request("GET")),
		controller.Begin(ctx, request("a method of a client")),
		controller.End(ctx, request("GET")),
	)
}

func flood(ctx context.Context, port observabilityadapter.Observability) error {
	for number := range int64(3000) {
		if err := port.Trace(ctx, span("", observabilitytypes.Attributes{"number": observabilitytypes.Integer(number)})); err != nil {
			return err
		}
	}

	return nil
}

func combinations(ctx context.Context, port observabilityadapter.Observability) error {
	for number := range int64(2100) {
		measured := duration(at(0), 1)
		measured.Attributes = observabilitytypes.Attributes{"number": observabilitytypes.Integer(number)}

		if err := port.Measure(ctx, measured); err != nil {
			return err
		}
	}

	return nil
}

func events(ctx context.Context, port observabilityadapter.Observability) error {
	err := port.SendEvents(ctx, []observabilitytypes.Event{
		{
			ID: "id-1", Position: 1204, Time: at(1766685600123),
			Text: `{"time":"2025-12-25T18:00:00.123Z","object":"Stay","objectId":"a \"b\" <ü>","changedFields":["checkedOutAt","room"]}`,
		},
		{ID: "id-2", Position: 1205, Time: at(1766685601000), Text: `{"time":"2025-12-25T18:00:01.000Z","object":"Guest"}`},
	})

	unsent, isUnsent := errors.AsType[*observabilityadapter.UnsentEvents](err)

	switch {
	case !isUnsent:
		return err
	case unsent.IsRefused:
		return fmt.Errorf("the port says refused: %w", err)
	default:
		return fmt.Errorf("the port says try again after %d ms: %w", unsent.RetryAfter.Milliseconds(), err)
	}
}

func wrongSpan(ctx context.Context, port observabilityadapter.Observability, name string) error {
	wrong := span("", nil)

	switch name {
	case "wrong trace id":
		wrong.TraceID = "4BF92F3577B34DA6A3CE929D0E0E4736"
	case "wrong span id":
		wrong.SpanID = "0000000000000000"
	case "wrong parent":
		wrong.ParentSpanID = "b7ad"
	}

	return port.Trace(ctx, wrong)
}

func open(ctx context.Context, place, timeLimit string) (observabilityadapter.Observability, error) {
	if timeLimit == "" {
		return observabilityadapter.NewDirectory(ctx, observabilityadapter.DirectoryConfig{Path: place, Service: "memo", Version: "1.4.0"})
	}

	milliseconds, err := strconv.Atoi(timeLimit)
	if err != nil {
		return nil, err
	}

	return observabilityadapter.NewCollector(ctx, observabilityadapter.CollectorConfig{
		Url: place, Service: "memo", Version: "1.4.0", TimeLimit: time.Duration(milliseconds) * time.Millisecond,
	})
}

func runAndClose(ctx context.Context, name, place, timeLimit string) error {
	port, err := open(ctx, place, timeLimit)
	if err != nil {
		return err
	}

	return errors.Join(run(ctx, name, port), closeInTime(port, timeLimit))
}

func closeInTime(port observabilityadapter.Observability, timeLimit string) error {
	started := time.Now()

	if err := port.Close(); err != nil || timeLimit == "" {
		return err
	}

	longest, err := time.ParseDuration(timeLimit + "ms")
	if took := time.Since(started); err == nil && took > longest+time.Second {
		return fmt.Errorf("the stop took %s with a timeLimit of %s", took, longest)
	}

	return err
}

func run(ctx context.Context, name string, port observabilityadapter.Observability) error {
	switch name {
	case "events":
		return events(ctx, port)
	case "flood":
		return flood(ctx, port)
	case "combinations":
		return combinations(ctx, port)
	case "wrong trace id", "wrong span id", "wrong parent":
		return wrongSpan(ctx, port, name)
	case "requests after the stop":
		return errors.Join(requests(ctx, port), port.Close(), requests(ctx, port))
	case "requests and a pause":
		defer time.Sleep(2500 * time.Millisecond)

		return requests(ctx, port)
	case "values":
		return values(ctx, port)
	case "days":
		return days(ctx, port)
	case "parallel":
		return parallel(ctx, port)
	case "infinite":
		return port.Measure(ctx, duration(at(0), math.Inf(1)))
	case "none":
		return port.Measure(ctx, duration(at(0), math.NaN()))
	case "early measurement":
		return port.Measure(ctx, duration(time.Time{}, 1))
	case "early span":
		return port.Trace(ctx, observabilitytypes.Span{StartedAt: at(-1000)})
	case "empty parent":
		return port.Trace(ctx, span("", nil))
	case "requests":
		return requests(ctx, port)
	case "one request":
		return observabilitycontroller.New(observabilitycontroller.ControllerPorts{Observability: port}).Record(ctx, request("", "GET", "", 404))
	case "active requests":
		return activeRequests(ctx, port)
	case "early request":
		early := request("find", "GET", "/stays/{id}", 200)
		early.StartedAt = at(-1000)

		return observabilitycontroller.New(observabilitycontroller.ControllerPorts{Observability: port}).Record(ctx, early)
	}

	return nil
}

func main() {
	if err := runAndClose(context.Background(), os.Args[1], os.Args[2], os.Args[3]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
