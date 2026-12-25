// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package caserun

import (
	"fmt"
	"io"
	"net"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
)

const (
	directoryOfTheDoors = temporary
	placeOfTheDoors     = "/run/doors"
	thisMachine         = "127.0.0.1"
)

var schemeOrPath = regexp.MustCompile(`^[a-z][a-z0-9+.-]*://|/.*$`)

type doors struct {
	ports     []string
	listeners []net.Listener
}

func portOn(value string) (string, error) {
	host, port, err := net.SplitHostPort(schemeOrPath.ReplaceAllString(value, ""))
	if err != nil {
		return "", nil
	}

	if host == thisMachine || host == "localhost" {
		return port, nil
	}

	if net.ParseIP(host) != nil {
		return "", fmt.Errorf("%s, and a program in the sandbox reaches only addresses on %s", value, thisMachine)
	}

	return "", nil
}

func openDoors(directory string, known values, names []string) (*doors, error) {
	d := &doors{}

	for _, name := range names {
		value, _ := known[name].(string)

		port, err := portOn(value)
		if err != nil {
			d.close()

			return nil, fmt.Errorf("%s is %w", name, err)
		}

		if port == "" || slices.Contains(d.ports, port) {
			continue
		}

		listener, err := net.Listen("unix", filepath.Join(directory, port))
		if err != nil {
			d.close()

			return nil, fmt.Errorf("opening the door to %s: %w", name, err)
		}

		d.ports, d.listeners = append(d.ports, port), append(d.listeners, listener)

		go lead(listener, "tcp", net.JoinHostPort(thisMachine, port))
	}

	return d, nil
}

func enter(ports []string) (*doors, error) {
	d := &doors{ports: ports}

	for _, port := range ports {
		listener, err := net.Listen("tcp", net.JoinHostPort(thisMachine, port))
		if err != nil {
			d.close()

			return nil, fmt.Errorf("listening on the port %s inside of the sandbox: %w", port, err)
		}

		d.listeners = append(d.listeners, listener)

		go lead(listener, "unix", filepath.Join(placeOfTheDoors, port))
	}

	return d, nil
}

func (d *doors) close() {
	for _, listener := range d.listeners {
		_ = listener.Close()
	}
}

func lead(listener net.Listener, network, address string) {
	for {
		from, err := listener.Accept()
		if err != nil {
			return
		}

		go func() {
			defer func() { _ = from.Close() }()

			to, err := net.Dial(network, address)
			if err != nil {
				return
			}
			defer func() { _ = to.Close() }()

			var both sync.WaitGroup

			both.Go(func() { forward(to, from) })
			both.Go(func() { forward(from, to) })
			both.Wait()
		}()
	}
}

func forward(to, from net.Conn) {
	_, _ = io.Copy(to, from)

	if half, can := to.(interface{ CloseWrite() error }); can {
		_ = half.CloseWrite()
	}
}
