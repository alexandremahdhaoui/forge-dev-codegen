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

package observability

import (
	"fmt"
	"slices"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	CatalogFile   = "zz_generated.measurements.yaml"
	WaitingEvents = "outbox.events"

	durationOfHTTPRequests = "http.server.request.duration"
	activeHTTPRequests     = "http.server.active_requests"
	durationOfCalls        = "rpc.server.call.duration"
	durationOfMessages     = "udp.server.message.duration"
	openSessions           = "udp.server.sessions"

	histogram     = "histogram"
	upDownCounter = "updowncounter"
	seconds       = "s"

	operation        = "operation"
	unknownOperation = "unknown"
	notStable        = "development"
	always           = "required"
)

func MetricsOfHTTP() []string { return []string{durationOfHTTPRequests, activeHTTPRequests} }

func MetricsOfGRPC() []string { return []string{durationOfCalls} }

func MetricsOfUDP(hasSessions bool) []string {
	if hasSessions {
		return []string{durationOfMessages, openSessions}
	}

	return []string{durationOfMessages}
}

type catalog struct {
	Groups []group `json:"groups"`
}

type group struct {
	ID         string      `json:"id"`
	Type       string      `json:"type"`
	MetricName string      `json:"metric_name,omitempty"`
	Instrument string      `json:"instrument,omitempty"`
	Unit       string      `json:"unit,omitempty"`
	Stability  string      `json:"stability,omitempty"`
	Brief      string      `json:"brief"`
	Attributes []attribute `json:"attributes,omitempty"`
}

type attribute struct {
	ID        string `json:"id,omitempty"`
	Ref       string `json:"ref,omitempty"`
	Type      *enum  `json:"type,omitempty"`
	Stability string `json:"stability,omitempty"`
	Brief     string `json:"brief,omitempty"`
	Level     any    `json:"requirement_level,omitempty"`
}

type enum struct {
	Members []member `json:"members"`
}

type member struct {
	ID        string `json:"id"`
	Value     string `json:"value"`
	Stability string `json:"stability"`
}

func present(name string) attribute { return attribute{Ref: name, Level: always} }

func presentWhen(name, condition string) attribute {
	return attribute{Ref: name, Level: map[string]string{"conditionally_required": condition}}
}

func groups() []group {
	return []group{
		{
			MetricName: durationOfHTTPRequests, Instrument: histogram, Unit: seconds,
			Brief: "The time from the start of a REST request to the start of its answer",
			Attributes: []attribute{
				present(operation), present("http.request.method"), present("url.scheme"),
				presentWhen("http.route", "an operation has the path of the request"),
				presentWhen("http.response.status_code", "the server answered"),
				presentWhen("error.type", "the status is 500 or higher, or the request ended without an answer"),
			},
		},
		{
			MetricName: activeHTTPRequests, Instrument: upDownCounter, Unit: "{request}",
			Brief:      "The number of REST requests and event streams that run now",
			Attributes: []attribute{present(operation), present("http.request.method"), present("url.scheme")},
		},
		{
			MetricName: durationOfCalls, Instrument: histogram, Unit: seconds,
			Brief: "The time from the start of a gRPC call to its answer",
			Attributes: []attribute{
				present(operation), present("rpc.system.name"), present("rpc.method"),
				presentWhen("rpc.status_code", "the server answered"),
				presentWhen("error.type", "the code is an error of the server, or the call ended without an answer"),
			},
		},
		{
			MetricName: durationOfMessages, Instrument: histogram, Unit: seconds,
			Brief:      "The time that the server needs for one UDP message",
			Attributes: []attribute{present(operation), presentWhen("error.type", "the server cannot read the message, or its method fails")},
		},
		{
			MetricName: openSessions, Instrument: upDownCounter, Unit: "{session}",
			Brief: "The number of open UDP sessions",
		},
		{
			MetricName: WaitingEvents, Instrument: upDownCounter, Unit: "{event}",
			Brief: "The number of events in the tables outbox that wait for a confirmation",
		},
	}
}

func Catalog(header, program string, drivers []cellmanifest.Driver) (string, error) {
	names, metrics := []string{unknownOperation}, []string{}

	for _, driver := range drivers {
		names = append(names, driver.Operations...)
		metrics = append(metrics, driver.Metrics...)
	}

	slices.Sort(names)

	operations := enum{}
	for _, name := range slices.Compact(names) {
		operations.Members = append(operations.Members, member{ID: name, Value: name, Stability: notStable})
	}

	written := catalog{Groups: []group{
		{
			ID: "registry." + program, Type: "attribute_group", Brief: "The operations of " + program,
			Attributes: []attribute{{
				ID: operation, Type: &operations, Stability: notStable,
				Brief: "The operationId of the OpenAPI document or the name of the rpc, and " + unknownOperation + " for every other request",
			}},
		},
		{
			ID: "attributes." + program, Type: "attribute_group", Brief: "The attributes of every metric and span of " + program,
			Attributes: []attribute{present("service.name"), present("service.version")},
		},
	}}

	for _, declared := range groups() {
		if !slices.Contains(metrics, declared.MetricName) {
			continue
		}

		metrics = slices.DeleteFunc(metrics, func(name string) bool { return name == declared.MetricName })

		declared.ID, declared.Type, declared.Stability = "metric."+declared.MetricName, "metric", notStable
		written.Groups = append(written.Groups, declared)
	}

	if len(metrics) > 0 {
		return "", fmt.Errorf("writing %s: a driver records the metric %q, which has no description", CatalogFile, metrics[0])
	}

	body, err := yaml.Marshal(written)
	if err != nil {
		return "", fmt.Errorf("writing %s: %w", CatalogFile, err)
	}

	return header + "\n" + string(body), nil
}
