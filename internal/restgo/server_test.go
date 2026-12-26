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

package restgo_test

import (
	"io"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restgo"
)

func eventsOf(t *testing.T, address string) *http.Response {
	t.Helper()

	asked, err := http.NewRequest(http.MethodGet, "http://"+address+"/authors/guest/notes/stream", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	asked.Header.Set("Authorization", "Bearer "+ticket)

	response, err := http.DefaultClient.Do(asked)
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("the stream starts with %v and the error %v", response, err)
	}

	return response
}

func openStream(t *testing.T, address string) func(t *testing.T) {
	t.Helper()

	response := eventsOf(t, address)

	return func(t *testing.T) {
		t.Helper()

		_, _ = io.ReadAll(response.Body)
		_ = response.Body.Close()
	}
}

func openRequest(t *testing.T, address string) func(t *testing.T) {
	t.Helper()

	connection, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}

	body := `{"links":{},"text":"slow","tone":"calm"}`
	raw := request("POST", "/notes", body)

	if _, err := io.WriteString(connection, strings.TrimSuffix(raw, body)); err != nil {
		t.Fatal(err)
	}

	return func(t *testing.T) {
		t.Helper()

		if _, err := io.WriteString(connection, body); err != nil {
			t.Error(err)
		}

		answer, err := io.ReadAll(connection)
		if err != nil || !strings.HasPrefix(string(answer), "HTTP/1.1 201 ") {
			t.Errorf("the request that was open at the signal gets %q and the error %v", answer, err)
		}
	}
}

func TestAGoServerStartsAnswersHealthChecksAndStopsLikeInRust(t *testing.T) {
	t.Parallel()

	built := buildGo(t)

	for name, hold := range map[string]func(*testing.T, string) func(*testing.T){"a stream": openStream, "a request": openRequest} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			programtest.Server{
				Prefix:  "GAME",
				Hold:    hold,
				Command: func() *exec.Cmd { return exec.Command(built.bin, append(settings(), "--driver-players=false")...) },
			}.Check(t)
		})
	}

	for name, test := range map[string]struct {
		words []string
		want  string
	}{
		"no driver at all": {
			[]string{"--driver-players=false", "--driver-rest=false"},
			"players: starting players: every driver is disabled, enable at least one of players, rest\n",
		},
		"an address that is none": {
			[]string{"--rest-addr=my-secret"},
			"players: binding the rest driver, which reads --rest-addr, GAME_REST_ADDR or the config file: binding the http driver to an address that is not shown because it may contain a secret, expected an IP address with a port like 127.0.0.1:8080: missing port in address\n",
		},
		"an address for the health checks that is none": {
			[]string{"--health-addr=my-secret"},
			"players: starting the health checks, which read --health-addr, GAME_HEALTH_ADDR or the config file: missing port in address\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var stderr strings.Builder

			command := exec.Command(built.bin, append(settings("--health-addr="+programtest.FreeAddress(t)), test.words...)...)
			command.Stderr = &stderr

			if err := command.Run(); err == nil || stderr.String() != test.want {
				t.Errorf("got  %v %s\nwant %s", err, stderr.String(), test.want)
			}
		})
	}
}

func TestAWrongServerIsRefusedByName(t *testing.T) {
	t.Parallel()

	const (
		players = "internal/driver/playersdriver"
		api     = "api/players.v1.yaml"
		cell    = players + "/forge-dev.yaml"
	)

	for name, test := range map[string]struct{ file, old, new, want string }{
		"a login without a subject":            {api, "      operationId: putPlayer\n", "      operationId: putPlayer\n      x-auth: bearer\n", "operation putPlayer calls Player.put: the operation has x-auth, and the method takes no subject"},
		"a parameter beside text":              {api, "/players/{tag}:", "/players/{tag}.json:", `operation putPlayer: invalid path segment "{tag}.json", a parameter must be the whole segment`},
		"an operation that no entry calls":     {cell, "    echoSlip:\n      method: Slip.echo\n", "", "the operation echoSlip has no entry in calls"},
		"a method that answers something else": {cell, "Slip.echo", "Note.refuse", "operation echoSlip calls Note.refuse: the operation answers Slip, and the method has no answer"},
		"a field that no property fills":       {"controllers.yaml", "  EchoSlip:\n", "  EchoSlip:\n    extra: string\n", "EchoSlip.extra gets no value"},
		"a program without the driver":         {"go.mod", "module example.org/players", "", "module"},
		"an unknown key of the layout":         {cell, "  calls:\n", "  port: 1\n  calls:\n", `unknown`},
		"a method that a controller has not":   {cell, "Slip.echo", "Slip.sing", "sing"},
		"two forms of one path with two names": {api, "  /slips/{state}:\n", "  /players/{other}:\n    get:\n      operationId: getOther\n      parameters:\n        - name: other\n          in: path\n          required: true\n          schema:\n            type: string\n      responses:\n        \"204\":\n          description: none\n  /slips/{state}:\n", "match the same requests, use the same parameter names"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := goprogramtest.Copy(t, "testdata/go")
			goprogramtest.DeclarePlayers(t, root)
			goprogramtest.Change(t, root, test.file, test.old, test.new)

			if _, err := goprogramtest.GenerateServer(t, root, players); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func TestAGoProgramWithoutALimitIsRefusedWithAnExample(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct{ old, new, want string }{
		"a login without a time limit": {
			"  GoogleVerifier:\n    timeLimit: 10s\n", "  GoogleVerifier: {}\n",
			`port "GoogleVerifier" calls another server and has no timeLimit. Add a line such as timeLimit: 5s below ports.GoogleVerifier`,
		},
		"a server without a limit of open requests": {
			"  rest:\n    enabled: true\n    limits:\n      openRequests: 256\n", "  rest:\n    enabled: true\n",
			`driver "rest" answers requests and has no openRequests. Add a line such as openRequests: 256 below drivers.rest.limits`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := goprogramtest.Copy(t, "testdata/go")
			goprogramtest.DeclarePlayers(t, root)
			goprogramtest.Build(t, root)
			goprogramtest.Change(t, root, "wiring.yaml", test.old, test.new)

			if _, err := goprogramtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func TestAServerStandsInADirectoryOfItsOwn(t *testing.T) {
	for _, place := range []string{"internal/driver/driver", "internal/driver/rest", "internal/adapter/restdriver", "internal/driver/rest_driver"} {
		if _, err := restgo.Generate([]byte("openapi: 3.1.0"), restgo.Options{Program: "players", SrcDir: place}); err == nil || !strings.Contains(err.Error(), "invalid directory "+place+", rest-go writes to internal/driver/NAMEdriver, such as internal/driver/restdriver") {
			t.Errorf("%s: %v", place, err)
		}
	}
}
