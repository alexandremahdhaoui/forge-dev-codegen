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
	plan "github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	placed "github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restgo"
)

func eventsOf(t *testing.T, address string) *http.Response {
	t.Helper()

	asked, err := http.NewRequest(http.MethodGet, "http://"+address+"/authors/"+guest+"/notes/stream", http.NoBody)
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
				Prefix: "GAME",
				Hold:   hold,
				Command: func() *exec.Cmd {
					return built.command(t, "--driver-players=false")
				},
			}.Check(t)
		})
	}

	for name, test := range map[string]struct {
		words []string
		want  string
	}{
		"no driver at all": {
			[]string{"--driver-players=false", "--driver-rest=false"},
			"starting players: every driver is disabled, enable at least one of players, rest\n",
		},
		"an address that is none": {
			[]string{"--rest-addr=my-secret"},
			"binding the rest driver, which reads --rest-addr, GAME_REST_ADDR or the config file: binding the http driver to an address that is not shown because it may contain a secret, expected an IP address with a port like 127.0.0.1:8080: missing port in address\n",
		},
		"an address for the health checks that is none": {
			[]string{"--health-addr=my-secret"},
			"starting the health checks, which read --health-addr, GAME_HEALTH_ADDR or the config file: missing port in address\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var stderr strings.Builder

			command := built.command(t, append([]string{"--health-addr=" + programtest.FreeAddress(t)}, test.words...)...)
			command.Stderr = &stderr

			if err := command.Run(); err == nil || programtest.BodiesOf(t, stderr.String()) != test.want {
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

func TestATypeThatTwoOperationsUseIsRefusedLikeInRust(t *testing.T) {
	t.Parallel()

	const (
		note  = "components schemas Note"
		links = note + " properties links"
		pages = note + " properties pages"
	)

	for name, test := range map[string]struct{ place, value, want string }{
		"a map without the type of its values": {links, "type: object", "outside it is any JSON value, and in controllers.yaml it is map of string"},
		"a map without a type":                 {links, "description: the links", "outside it is any JSON value, and in controllers.yaml it is map of string"},
		"a map with other values":              {links, "type: object\nadditionalProperties:\n  type: integer", "outside it is integer, and in controllers.yaml it is string"},
		"a list instead of a map":              {links, "type: array\nitems:\n  type: string", "outside it is list of string, and in controllers.yaml it is map of string"},
		"a named type instead of a map":        {links, "$ref: \"#/components/schemas/FoundNote\"", "outside it is FoundNote, and in controllers.yaml it is map of string"},
		"a number that can be null":            {pages, "type:\n  - integer\n  - \"null\"", "outside it is optional of integer, and in controllers.yaml it is integer"},
		"a property that can be missing":       {note + " required", "- id\n- author\n- links\n- text\n- tone", "outside it is optional of integer, and in controllers.yaml it is integer"},
		"a property without a field":           {note + " properties color", "type: string", "Note.color has no field in Note"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			refusals := map[string]string{}

			for language, generate := range map[string]func(root string) (map[string]string, error){
				"go": func(root string) (map[string]string, error) {
					return goprogramtest.GenerateServer(t, root, "internal/driver/restdriver")
				},
				"rust": func(root string) (map[string]string, error) { return programtest.GenerateCell(t, root, "driver/rest") },
			} {
				root := goprogramtest.Copy(t, "testdata/"+language)
				goprogramtest.DeclarePlayers(t, root)
				programtest.Set(t, root, "api/notes.v1.yaml", test.place, test.value)

				if _, err := generate(root); err != nil {
					refusals[language] = err.Error()
				}
			}

			if refusals["go"] != refusals["rust"] || !strings.Contains(refusals["go"], test.want) {
				t.Errorf("Go   %s\nRust %s\nwant %s", refusals["go"], refusals["rust"], test.want)
			}
		})
	}
}

func TestALoginThatReadsAnIDWithoutTheFormatUUIDIsRefusedInBothLanguages(t *testing.T) {
	t.Parallel()

	const (
		account = "components schemas Account properties accountId"
		refused = "the login takes the id of the user from accountId, and an event names a user only by UUID. Add format: uuid to this property"
	)

	for value, want := range map[string]string{
		"type: string":                refused,
		"type: string\nformat: date":  refused,
		"type: string\nminLength: 36": refused,
		"type: string\nformat: uuid":  "",
	} {
		for language, generate := range map[string]func(root string) (map[string]string, error){
			"go": func(root string) (map[string]string, error) {
				return goprogramtest.GenerateServer(t, root, "internal/adapter/placesclientadapter")
			},
			"rust": func(root string) (map[string]string, error) {
				return programtest.GenerateCell(t, root, "adapter/places_client")
			},
		} {
			root := goprogramtest.Copy(t, "testdata/"+language)
			goprogramtest.DeclarePlayers(t, root)
			programtest.Set(t, root, "api/places.v1.yaml", account, value)

			_, err := generate(root)
			if (err == nil) != (want == "") || err != nil && (!strings.Contains(err.Error(), want) || !placed.IsPlaced(err)) {
				t.Errorf("%q in %s gives %v, want %q with a place", value, language, err, want)
			}

			goprogramtest.Change(t, root, "controllers.yaml", "    - client\n    - secret\n  spec:\n    client:\n      port: PlacesClient\n      rpc: getAccount\n      request:\n        ticket: token\n      reply:\n        id: account_id\n", "    - secret\n")

			if _, err := generate(root); err != nil {
				t.Errorf("%q in %s without a login over this client gives %v", value, language, err)
			}
		}
	}
}

func TestAGoProgramWithoutALimitIsRefusedWithAnExample(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct{ old, new, want string }{
		"a login without a time limit": {
			goprogramtest.PolicyOfTheLogin, "",
			`adapter "google_verifier_jwks" of port "GoogleVerifier" waits for an answer and has no timeLimit. Add a line such as timeLimit: 5s below ports.GoogleVerifier.adapters.google_verifier_jwks.adapterPolicy.defaultOperation`,
		},
		"a login with a time limit in the old place": {
			goprogramtest.PolicyOfTheLogin, "  GoogleVerifier:\n    timeLimit: 60s\n",
			`unknown key "timeLimit" below ports.GoogleVerifier, write timeLimit below ports.GoogleVerifier.adapters.google_verifier_jwks.adapterPolicy.defaultOperation`,
		},
		"a login with a limit of concurrent calls": {
			goprogramtest.PolicyOfTheLogin, goprogramtest.PolicyOfTheLogin + "          maxConcurrentCalls: 5\n",
			`adapter "google_verifier_jwks" of port "GoogleVerifier" takes no maxConcurrentCalls, remove maxConcurrentCalls`,
		},
		"a server without a time limit for its metrics": {
			"    default: observability_directory\n    adapters:\n      observability_collector:\n        adapterPolicy:\n          defaultOperation:\n            timeLimit: 5s\n", "    default: observability_directory\n",
			`adapter "observability_collector" of port "Observability" waits for an answer and has no timeLimit. Add a line such as timeLimit: 5s below ports.Observability.adapters.observability_collector.adapterPolicy.defaultOperation`,
		},
		"a server with the time limit of its metrics in the old place": {
			"    default: observability_directory\n", "    default: observability_directory\n    timeLimit: 5s\n",
			`unknown key "timeLimit" below ports.Observability, write timeLimit below ports.Observability.adapters.observability_collector.adapterPolicy.defaultOperation`,
		},
		"a client without a time limit": {
			goprogramtest.PolicyOfThePlaces, "",
			`adapter "places_client" of port "PlacesClient" waits for an answer and has no timeLimit. Add a line such as timeLimit: 5s below ports.PlacesClient.adapters.places_client.adapterPolicy.defaultOperation`,
		},
		"a client with a time limit in the old place": {
			goprogramtest.PolicyOfThePlaces, "  PlacesClient:\n    timeLimit: 5s\n",
			`unknown key "timeLimit" below ports.PlacesClient, write timeLimit below ports.PlacesClient.adapters.places_client.adapterPolicy.defaultOperation`,
		},
		"a client with a limit of concurrent calls and no time limit": {
			goprogramtest.PolicyOfThePlaces, strings.Replace(goprogramtest.PolicyOfThePlaces, "defaultOperation:\n            timeLimit: 5s", "maxConcurrentCalls: 5", 1),
			`adapter "places_client" of port "PlacesClient" waits for an answer and has no timeLimit. Add a line such as timeLimit: 5s below ports.PlacesClient.adapters.places_client.adapterPolicy.defaultOperation`,
		},
		"a server without limits": {
			"  rest:\n    enabled: true\n    limits:\n      openRequests: 256\n      requestTimeLimit: 30s\n", "  rest:\n    enabled: true\n",
			`driver "rest" answers requests and has no openRequests. Add a line such as openRequests: 256 below drivers.rest.limits` + "\n" +
				`driver "rest" answers requests and has no requestTimeLimit. Add a line such as requestTimeLimit: 30s below drivers.rest.limits`,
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

func TestAnAdapterThatIsNotTheDefaultNeedsItsTimeLimitToo(t *testing.T) {
	t.Parallel()

	const want = `adapter "google_verifier_jwks" of port "GoogleVerifier" waits for an answer and has no timeLimit. Add a line such as timeLimit: 5s below ports.GoogleVerifier.adapters.google_verifier_jwks.adapterPolicy.defaultOperation`

	for language, generator := range map[string]struct {
		build    func(*testing.T, string) map[string]string
		generate func(*testing.T, string) (map[string]string, error)
	}{
		"go":   {goprogramtest.Build, goprogramtest.GenerateRoot},
		"rust": {programtest.Build, programtest.GenerateRoot},
	} {
		root := goprogramtest.Copy(t, "testdata/"+language)
		goprogramtest.DeclarePlayers(t, root)
		generator.build(t, root)
		goprogramtest.Change(t, root, "controllers.yaml", "          - jwks\n        spec:\n", "          - jwks\n          - secret\n        spec:\n")
		goprogramtest.Change(t, root, "wiring.yaml", goprogramtest.PolicyOfTheLogin, "  GoogleVerifier:\n    default: google_verifier_secret\n")

		if _, err := generator.generate(t, root); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got  %v\nwant %s", language, err, want)
		}
	}
}

func TestGoAndRustWriteTheSameFinalNumbers(t *testing.T) {
	t.Parallel()

	written := map[string]string{}

	for language, build := range map[string]func(*testing.T, string) map[string]string{"go": goprogramtest.Build, "rust": programtest.Build} {
		root := goprogramtest.Copy(t, "testdata/"+language)
		goprogramtest.DeclarePlayers(t, root)
		_, written[language], _ = strings.Cut(build(t, root)[plan.PoliciesFile], "\n")
	}

	if written["go"] != written["rust"] || !strings.Contains(written["go"], "  PlacesClient:\n") {
		t.Errorf("Go\n%s\nRust\n%s", written["go"], written["rust"])
	}
}

func TestAServerStandsInADirectoryOfItsOwn(t *testing.T) {
	for _, place := range []string{"internal/driver/driver", "internal/driver/rest", "internal/adapter/restdriver", "internal/driver/rest_driver", "internal/adapter/clientadapter", "internal/adapter/places_client", "internal/driver/placesclientadapter"} {
		if _, err := restgo.Generate([]byte("openapi: 3.1.0"), restgo.Options{Program: "players", SrcDir: place}); err == nil || !strings.Contains(err.Error(), "invalid directory "+place+", rest-go writes to internal/driver/NAMEdriver, such as internal/driver/restdriver") {
			t.Errorf("%s: %v", place, err)
		}
	}
}
