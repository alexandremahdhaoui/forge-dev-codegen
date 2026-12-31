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
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

var serviceUnavailable = answered(503, map[string]any{"type": "about:blank", "title": "Service Unavailable", "status": 503})

func answered(status int, fields map[string]any) string {
	return fmt.Sprintf("%d %q Content-Type=\"application/problem+json\"", status, must(json.Marshal(fields)))
}

func checkTheFormOfEveryError(t *testing.T, inGo, inRust *program) {
	t.Helper()

	standard := func(status int, title string) string {
		return answered(status, map[string]any{"type": "about:blank", "title": title, "status": status})
	}

	own := func(status int, name, title, detail string, values map[string]any) string {
		fields := map[string]any{"type": "/errors/" + name, "title": title, "status": status, "detail": detail}
		for value, text := range values {
			fields[value] = text
		}

		return answered(status, fields)
	}

	wrong := func(mistakes ...map[string]any) string {
		detail := "1 value of the request is wrong."
		if len(mistakes) > 1 {
			detail = fmt.Sprintf("%d values of the request are wrong.", len(mistakes))
		}

		return own(400, "requestNotValid", "Request not valid", detail, map[string]any{"errors": mistakes})
	}

	mistake := func(name, detail, key, place string) map[string]any {
		return map[string]any{"type": "/errors/" + name, "detail": detail, key: place}
	}

	notUTF8 := func(parameter string) string {
		return wrong(mistake("valueHasWrongForm", "The value "+parameter+" must be valid UTF-8.", "parameter", parameter))
	}

	withoutALogin := func(sent string) string { return strings.Replace(sent, login+"\r\n", "", 1) }

	for _, p := range []*program{inGo, inRust} {
		p.start(t)

		for name, sent := range map[string]struct{ address, raw, want, header string }{
			"a path that is not valid UTF-8":                 {p.players, request("PUT", "/players/%ff?cursor=abc", smallest), notUTF8("tag"), ""},
			"a path that is not valid UTF-8 without a login": {p.notes, withoutALogin(request("DELETE", "/notes/%e8%aa", "")), notUTF8("noteId"), ""},
			"a query that is not valid UTF-8":                {p.notes, request("GET", "/authors/"+guest+"/notes?after=a%ffb", ""), notUTF8("after"), ""},
			"a required query that is not valid UTF-8":       {p.players, request("PUT", "/players/0001?cursor=%e8%aa", smallest), notUTF8("cursor"), ""},
			"a number in a query that is not valid UTF-8":    {p.players, request("PUT", player+"&page=1%ff", smallest), notUTF8("page"), ""},
			"a text that is not valid UTF-8": {
				p.players, request("PUT", player, "{\"alias\":\"\xff\",\"homes\":[]}"),
				wrong(mistake("valueHasWrongForm", "The body must be valid JSON.", "pointer", "#")), "",
			},
			"several wrong values": {
				p.players, request("PUT", "/players/0001?page=many", `{"alias":7,"homes":[{"street":"Rue"},{}],"scores":{"a/b ü":"x"}}`),
				wrong(
					mistake("valueIsMissing", "The value cursor is required.", "parameter", "cursor"),
					mistake("valueHasWrongForm", "The value page must be an integer.", "parameter", "page"),
					mistake("valueHasWrongForm", "The value alias must be a text.", "pointer", "#/alias"),
					mistake("valueIsMissing", "The value homes/1/street is required.", "pointer", "#/homes/1/street"),
					mistake("valueHasWrongForm", "The value scores/a~1b%20%C3%BC must be a number.", "pointer", "#/scores/a~1b%20%C3%BC"),
				), "",
			},
			"a wrong content type":   {p.players, request("PUT", player, smallest, "Content-Type: text/plain"), standard(415, "Unsupported Media Type"), ""},
			"a text above the limit": {p.players, request("PUT", player, bodyWith(longestBody+1)), standard(413, "Content Too Large"), ""},
			"an unknown path":        {p.players, request("GET", "/other/%ff", ""), standard(404, "Not Found"), ""},
			"an unknown method":      {p.players, request("DELETE", player, ""), standard(405, "Method Not Allowed"), `Allow="PUT"`},
			"a request without a ticket": {
				p.notes, withoutALogin(request("DELETE", "/notes/"+guest+"-1", "")), standard(401, "Unauthorized"), `Www-Authenticate="Bearer"`,
			},
			"a request with a wrong ticket": {
				p.notes, strings.Replace(request("DELETE", "/notes/"+guest+"-1", ""), login, "Authorization: Bearer wrong", 1),
				standard(401, "Unauthorized"), `Www-Authenticate="Bearer error=\"invalid_token\""`,
			},
			"an error of the author with a value": {
				p.notes, request("GET", "/notes/a%22b", ""),
				own(404, "noteIsUnknown", "Note is unknown", `no note has the id "a"b"`, map[string]any{"noteId": `a"b`}), "",
			},
			"an error of the author with a pause": {
				p.notes, request("POST", "/refusals?reason=many", ""),
				own(429, "reasonsAreTooMany", "Reasons are too many", "too many reasons", nil), `Retry-After="90"`,
			},
		} {
			if got := send(t, sent.address, sent.raw); !strings.HasPrefix(got, sent.want) || !strings.Contains(got, sent.header) {
				t.Errorf("%s answers %s with %s, want %s and the header %s", p.language, name, got, sent.want, sent.header)
			}
		}
	}
}
