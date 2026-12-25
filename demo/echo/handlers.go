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
	"fmt"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

func NewCLIHandlers() CLIHandlers {
	return CLIHandlers{
		Serve: func(args []string) int {
			if err := serve(args); err != nil {
				fmt.Fprintf(os.Stderr, "echo: %v\n", err)

				return 1
			}

			return 0
		},
	}
}

func serve(args []string) error {
	config, err := LoadEchoConfig(args)
	if err != nil {
		return fmt.Errorf("resolving config: %w", err)
	}

	socket, err := net.ListenPacket("udp", config.GameAddr)
	if err != nil {
		return fmt.Errorf("listening on %q: %w", config.GameAddr, err)
	}

	defer func() { _ = socket.Close() }()

	if err := startHealthChecks(config.HealthAddr); err != nil {
		return err
	}

	datagram := make([]byte, config.LongestDatagram)

	for {
		size, sender, err := socket.ReadFrom(datagram)
		if err != nil {
			return fmt.Errorf("reading a datagram: %w", err)
		}

		name, known := strings.CutPrefix(string(datagram[:size]), config.RoomKey+" ")
		if !known || slices.Contains(config.Blocked, name) {
			continue
		}

		if _, err := socket.WriteTo([]byte(answerTo(name, config)), sender); err != nil {
			return fmt.Errorf("answering %s: %w", sender, err)
		}
	}
}

func startHealthChecks(address string) error {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("listening for the health checks on %q: %w", address, err)
	}

	yes := func(answer http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(answer, "ok") }
	paths := http.NewServeMux()
	paths.HandleFunc("/healthz", yes)
	paths.HandleFunc("/readyz", yes)

	go func() { _ = (&http.Server{Handler: paths, ReadHeaderTimeout: time.Second}).Serve(listener) }()

	return nil
}

func answerTo(name string, config EchoConfig) string {
	words := []string{config.Greeting, name}
	if title, held := config.Titles[name]; held {
		words = []string{config.Greeting, title, name}
	}

	answer := strings.Join(words, " ")
	if config.Voice == "loud" {
		return strings.ToUpper(answer)
	}

	return answer
}
