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
	"fmt"
	"strings"
	"testing"
)

func checkTheFormOfEveryError(t *testing.T, inGo, inRust *program) {
	t.Helper()

	refused := func(status int, errorType, message string) string {
		body := fmt.Sprintf(`{"type":%q,"status":%d,"message":%q}`, errorType, status, message)

		return fmt.Sprintf("%d %q Content-Type=\"application/json\"", status, body)
	}

	for _, p := range []*program{inGo, inRust} {
		p.start(t)

		for name, sent := range map[string]struct{ address, raw, want string }{
			"a path that is not valid UTF-8": {
				p.players, request("PUT", "/players/%ff?cursor=abc", smallest),
				refused(400, "requestNotValid", `validating "tag": the value is not valid UTF-8`),
			},
			"a path that is not valid UTF-8 without a login": {
				p.notes, strings.Replace(request("DELETE", "/notes/%e8%aa", ""), login+"\r\n", "", 1),
				refused(400, "requestNotValid", `validating "noteId": the value is not valid UTF-8`),
			},
			"a query that is not valid UTF-8": {
				p.notes, request("GET", "/authors/guest/notes?after=a%ffb", ""),
				refused(400, "requestNotValid", `validating "after": the value is not valid UTF-8`),
			},
			"a required query that is not valid UTF-8": {
				p.players, request("PUT", "/players/0001?cursor=%e8%aa", smallest),
				refused(400, "requestNotValid", `validating "cursor": the value is not valid UTF-8`),
			},
			"a number in a query that is not valid UTF-8": {
				p.players, request("PUT", player+"&page=1%ff", smallest),
				refused(400, "requestNotValid", `validating "page": the value is not valid UTF-8`),
			},
			"a text that is not valid UTF-8": {
				p.players, request("PUT", player, "{\"alias\":\"\xff\",\"homes\":[]}"),
				refused(400, "requestNotValid", `validating "body": the text is no JSON`),
			},
			"a wrong content type": {
				p.players, request("PUT", player, smallest, "Content-Type: text/plain"),
				refused(415, "contentTypeNotJson", `validating "body": the header content-type is not application/json`),
			},
			"a text above the limit": {
				p.players, request("PUT", player, bodyWith(longestBody+1)),
				refused(413, "bodyTooLarge", `validating "body": the text cannot be read`),
			},
			"an unknown path": {
				p.players, request("GET", "/other/%ff", ""),
				refused(404, "pathNotFound", "no operation has this path"),
			},
			"an unknown method": {
				p.players, request("DELETE", player, ""),
				refused(405, "methodNotAllowed", "no operation of this path has this method"),
			},
		} {
			if got := send(t, sent.address, sent.raw); !strings.HasPrefix(got, sent.want) {
				t.Errorf("%s answers %s with %s, want %s", p.language, name, shorten(got), sent.want)
			}
		}
	}
}
