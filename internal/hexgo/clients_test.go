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

package hexgo_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
)

const (
	cellOfRooms   = "internal/adapter/hotelroomsclientadapter"
	policyOfRooms = "ports:\n  HotelRoomsClient:\n    adapters:\n      hotel_rooms_client:\n        adapterPolicy:\n          defaultOperation:\n            timeLimit: 5s\n"

	documentOfRooms = `openapi: 3.1.0
paths:
  /rooms:
    get:
      operationId: watchRooms
      responses:
        "200":
          description: One event for each new room
          content:
            text/event-stream:
              schema:
                $ref: "#/components/schemas/Room"
  /rooms/{id}:
    get:
      operationId: findRoom
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: The room
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Room"
    delete:
      operationId: closeRoom
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        "204":
          description: The room is closed
components:
  schemas:
    Room:
      type: object
      required:
        - guestURL
      properties:
        guestURL:
          type: string
`
	findRoom = `package frontdeskcontroller

import (
	"context"

	"example.org/stores/internal/types/hotelroomsclienttypes"
	"example.org/stores/internal/types/storestypes"
)

func (c *controller) Find(ctx context.Context, ports ReadOnlyPorts) (storestypes.Stay, error) {
	room, err := ports.HotelRoomsClient.FindRoom(ctx, hotelroomsclienttypes.FindRoomRequest{Id: "1 0/1"})

	return storestypes.Stay{GuestId: room.GuestUrl, Room: "101"}, err
}
`
)

func storesWithAClient(t *testing.T) string {
	t.Helper()

	root := copyOfTheStores(t)
	goprogramtest.Change(t, root, "controllers.yaml", bookMethod, bookMethod+"      find:\n        answer: Stay\n")
	goprogramtest.Change(t, root, "controllers.yaml", "      - StaySubscribe\n", "      - StaySubscribe\n      - HotelRoomsClient\n")
	goprogramtest.Change(t, root, "wiring.yaml", "storage:\n", policyOfRooms+"storage:\n")
	goprogramtest.Change(t, root, "internal/driver/clidriver/cli.yaml", bookCommand, bookCommand+findCommand)
	goprogramtest.Change(t, root, "forge-dev.yaml", "    - driver/clidriver\n", "    - driver/clidriver\n    - adapter/hotelroomsclientadapter\n")
	goprogramtest.Write(t, root, cellOfRooms+"/forge-dev.yaml", "name: stores\nkind: rest\nopenapi:\n  specPath: ../../../api/rooms.v1.yaml\n")
	goprogramtest.Write(t, root, "api/rooms.v1.yaml", documentOfRooms)
	goprogramtest.Write(t, root, "internal/controller/frontdeskcontroller/find.go", findRoom)

	return root
}

func TestACommandThatOnlyReadsCallsAnotherProgramAndNeverChangesIt(t *testing.T) {
	t.Parallel()

	root := storesWithAClient(t)
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "vet", "./...")

	bin, home := filepath.Join(t.TempDir(), "stores"), t.TempDir()
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/stores")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"guestURL":"`+r.Method+" "+r.RequestURI+`"}`)
	}))
	defer server.Close()

	stdout, stderr, code := play(t, bin, home, "", "find", "--hotel-storage-sqlite-path="+home+"/hotel.db", "--hotel-rooms-client-base-url="+server.URL, "--hotel-rooms-client-default-operation-time-limit=1m")
	if want := "GET /rooms/1%200%2F1 stays in 101\n"; code != 0 || stdout != want {
		t.Errorf("the program ends with %d and prints %q, want %q\n%s", code, stdout, want, stderr)
	}

	goprogramtest.Write(t, root, "internal/controller/frontdeskcontroller/find.go", strings.Replace(findRoom, "FindRoom(ctx, hotelroomsclienttypes.FindRoomRequest", "CloseRoom(ctx, hotelroomsclienttypes.CloseRoomRequest", 1))
	refusedByTheCompiler(t, root, "ports.HotelRoomsClient.CloseRoom undefined")
}

func TestAClientThatNoProgramCanUseIsRefusedByName(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct{ file, old, new, want string }{
		"a client without its cell": {
			"forge-dev.yaml", "    - adapter/hotelroomsclientadapter\n", "",
			`controller "FrontDesk": port HotelRoomsClient is not declared, give the entry a kind, or add the cell of a client such as adapter/placesclientadapter`,
		},
		"a client without a time limit": {
			"wiring.yaml", policyOfRooms, "",
			`adapter "hotel_rooms_client" of port "HotelRoomsClient" waits for an answer and has no timeLimit. Add a line such as timeLimit: 5s below ports.HotelRoomsClient.adapters.hotel_rooms_client.adapterPolicy.defaultOperation`,
		},
		"a client that needs a token": {
			"api/rooms.v1.yaml", "      operationId: findRoom\n", "      operationId: findRoom\n      x-auth: bearer\n",
			`consumes port "TokenSource" and no cell provides an adapter for it`,
		},
		"a login through a stream": {
			"controllers.yaml", "controllers:\n",
			"login:\n  adapters:\n    - client\n  spec:\n    client:\n      port: HotelRoomsClient\n      rpc: watchRooms\n      request: {}\n      reply:\n        id: guestURL\ncontrollers:\n  Door:\n    methods:\n      open:\n        subject: true\n",
			`login: declaring the client adapter of TicketVerifier: rpc "watchRooms" of port "HotelRoomsClient" answers a stream, and a login needs exactly one answer`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := storesWithAClient(t)
			goprogramtest.Change(t, root, test.file, test.old, test.new)

			for _, generate := range []func() (map[string]string, error){
				func() (map[string]string, error) { return goprogramtest.GenerateCommands(t, root) },
				func() (map[string]string, error) { return goprogramtest.GenerateServer(t, root, cellOfRooms) },
			} {
				files, err := generate()
				if err != nil {
					t.Fatal(err)
				}

				for file, content := range files {
					goprogramtest.Write(t, root, file, content)
				}
			}

			if _, err := goprogramtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}
