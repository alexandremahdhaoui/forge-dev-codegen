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

package collectorgen

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
)

const (
	Events  = "events"
	Metrics = "metrics"
	Traces  = "traces"

	endOfTheQueueOfEvents = "-events"
	highestPort           = 65535
)

var (
	signals     = []string{Events, Metrics, Traces}
	secretNames = []string{"api-key", "authorization", "cookie", "proxy-authorization", "x-api-key"}

	nameRe     = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	headerRe   = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	addedPaths = regexp.MustCompile(`/v1/(logs|metrics|traces)/?$`)
)

type Exporter struct {
	Name    string
	URL     string
	Headers map[string]string
	Signals []string
}

type Settings struct {
	Addr      string
	Directory string
	Exporters []Exporter
}

func Read(layout map[string]any) (Settings, error) {
	addr, wrongAddr := textOf(layout, "addr", "the address on which the collector listens, for example 0.0.0.0:4318", refuseAddr)
	directory, wrongDirectory := textOf(layout, "directory", "the place of the event files and the queues, for example /var/lib/observability", refuseDirectory)
	exporters, wrongExporters := exportersOf(layout)

	return Settings{Addr: addr, Directory: directory, Exporters: exporters},
		errors.Join(refuseUnknownKeys(layout, "addr", "directory", "exporters"), wrongAddr, wrongDirectory, wrongExporters)
}

func exportersOf(layout map[string]any) ([]Exporter, error) {
	value, isThere := layout["exporters"]
	if !isThere {
		return nil, errors.New("exporters is missing, name at least one place that gets the metrics and the traces")
	}

	entries, isList := value.([]any)
	if !isList || len(entries) == 0 {
		return nil, refusal.At(errors.New("exporters needs a list with at least one entry of name, url and signals"), "exporters")
	}

	exporters, mistakes := []Exporter{}, []error{}

	for i, entry := range entries {
		exporter, err := exporterOf(entry)
		if err == nil && slices.ContainsFunc(exporters, func(earlier Exporter) bool { return earlier.Name == exporter.Name }) {
			err = refusal.At(fmt.Errorf("two exporters have the name %q, each queue on the disk needs its own name", exporter.Name), "name")
		}

		mistakes = append(mistakes, refusal.At(err, "exporters", i))
		exporters = append(exporters, exporter)
	}

	if err := errors.Join(mistakes...); err != nil {
		return nil, err
	}

	for _, signal := range []string{Metrics, Traces} {
		if len(exportersWith(exporters, signal)) == 0 {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("no exporter takes the %s, the collector would answer 404 and the servers would lose them, so add %s to the signals of an exporter", signal, signal), "exporters"))
		}
	}

	return exporters, errors.Join(mistakes...)
}

func exporterOf(entry any) (Exporter, error) {
	values, isMap := entry.(map[string]any)
	if !isMap {
		return Exporter{}, errors.New("an exporter needs the keys name, url and signals")
	}

	name, wrongName := textOf(values, "name", "the name of the place, for example fast-store", refuseName)
	address, wrongURL := textOf(values, "url", "the address of the place, for example http://fast-store:4000/v1/otlp", refuseURL)
	headers, wrongHeaders := headersOf(values)
	taken, wrongSignals := signalsOf(values)

	return Exporter{Name: name, URL: address, Headers: headers, Signals: taken},
		errors.Join(refuseUnknownKeys(values, "headers", "name", "signals", "url"), wrongName, wrongURL, wrongHeaders, wrongSignals)
}

func headersOf(values map[string]any) (map[string]string, error) {
	value, isThere := values["headers"]
	if !isThere {
		return map[string]string{}, nil
	}

	held, isMap := value.(map[string]any)
	if !isMap || len(held) == 0 {
		return nil, refusal.At(errors.New("headers needs at least one header with its value, or leave the key out"), "headers")
	}

	headers, mistakes := map[string]string{}, []error{}

	for _, name := range slices.Sorted(maps.Keys(held)) {
		text, err := textOf(held, name, "", refuseNothing)
		if err == nil {
			err = refusal.At(refuseHeader(name, headers), name)
		}

		mistakes = append(mistakes, refusal.At(err, "headers"))
		headers[name] = text
	}

	return headers, errors.Join(mistakes...)
}

func signalsOf(values map[string]any) ([]string, error) {
	value, isThere := values["signals"]
	if !isThere {
		return nil, fmt.Errorf("signals is missing, list which of %s this place gets", strings.Join(signals, ", "))
	}

	entries, isList := value.([]any)
	if !isList || len(entries) == 0 {
		return nil, refusal.At(fmt.Errorf("signals needs a list with at least one of %s", strings.Join(signals, ", ")), "signals")
	}

	taken, mistakes := []string{}, []error{}

	for i, entry := range entries {
		signal, isText := entry.(string)

		switch {
		case !isText || !slices.Contains(signals, signal):
			mistakes = append(mistakes, refusal.At(fmt.Errorf("unknown signal %v, the signals are %s", entry, strings.Join(signals, ", ")), "signals", i))
		case slices.Contains(taken, signal):
			mistakes = append(mistakes, refusal.At(fmt.Errorf("the signal %s stands twice in this list", signal), "signals", i))
		}

		taken = append(taken, signal)
	}

	return taken, errors.Join(mistakes...)
}

func refuseUnknownKeys(values map[string]any, known ...string) error {
	mistakes := []error{}

	for _, key := range slices.Sorted(maps.Keys(values)) {
		if !slices.Contains(known, key) {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("unknown key %q, the keys are %s", key, strings.Join(known, ", ")), key))
		}
	}

	return errors.Join(mistakes...)
}

func textOf(values map[string]any, key, meaning string, refuse func(string) error) (string, error) {
	value, isThere := values[key]
	if !isThere {
		return "", fmt.Errorf("%s is missing, write %s", key, meaning)
	}

	text, isText := value.(string)

	switch {
	case !isText || text == "":
		return "", refusal.At(fmt.Errorf("%s needs a text, put a number into quotes", key), key)
	case strings.ContainsAny(text, "$\r\n"):
		return "", refusal.At(fmt.Errorf("%s holds a $ or a line break, the collector would replace the text after a $", key), key)
	}

	return text, refusal.At(refuse(text), key)
}

func refuseNothing(string) error { return nil }

func refuseAddr(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("addr %q is no address with a port, write for example 0.0.0.0:4318", addr)
	}

	if number, err := strconv.Atoi(port); err != nil || number < 1 || number > highestPort {
		return fmt.Errorf("addr %q needs a port from 1 to %d, because the servers must know it", addr, highestPort)
	}

	return nil
}

func refuseDirectory(directory string) error {
	if !path.IsAbs(directory) || path.Clean(directory) != directory || directory == "/" {
		return fmt.Errorf("directory %q is no complete path, write for example /var/lib/observability", directory)
	}

	return nil
}

func refuseName(name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("name %q may hold only lower case letters, digits and dashes, and it starts with a letter", name)
	}

	if strings.HasSuffix(name, endOfTheQueueOfEvents) {
		return fmt.Errorf("name %q ends with %s, and the engine uses this end for the queue of the events", name, endOfTheQueueOfEvents)
	}

	return nil
}

func refuseURL(address string) error {
	read, err := url.Parse(address)
	if err != nil || (read.Scheme != "http" && read.Scheme != "https") || read.Host == "" {
		return errors.New("url needs http:// or https:// and a host, for example http://fast-store:4000/v1/otlp")
	}

	if read.User != nil || read.RawQuery != "" || read.Fragment != "" {
		return errors.New("url may hold no user, no password, no ? and no #, because git holds no secret")
	}

	if added := addedPaths.FindString(read.Path); added != "" {
		return fmt.Errorf("url ends with %s, and the collector adds this part itself, so leave it out", added)
	}

	return nil
}

func refuseHeader(name string, earlier map[string]string) error {
	if !headerRe.MatchString(name) {
		return fmt.Errorf("the header %q may hold only letters, digits and dashes", name)
	}

	if slices.Contains(secretNames, strings.ToLower(name)) {
		return fmt.Errorf("the header %s carries a secret, and git holds no secret", name)
	}

	for other := range earlier {
		if strings.EqualFold(other, name) {
			return fmt.Errorf("the headers %s and %s are the same header", other, name)
		}
	}

	return nil
}

func exportersWith(exporters []Exporter, signal string) []Exporter {
	return slices.DeleteFunc(slices.Clone(exporters), func(e Exporter) bool { return !slices.Contains(e.Signals, signal) })
}
