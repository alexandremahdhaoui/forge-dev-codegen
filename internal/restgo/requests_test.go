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
	"slices"
	"strings"
)

const (
	player   = "/players/0001?cursor=abc"
	smallest = `{"alias":"Linus","homes":[]}`
	slip     = `{"text":"a","pinned":null,"mood":null,"count":null,"tags":[],"place":null}`

	sentTrace   = "abc00000000000000000000000000001"
	longestBody = 2 << 20

	guest  = "0c6d2f4e-1f43-4a57-9a43-5d4f0a1b2c3d"
	ticket = "ticket-of-the-guest"
	login  = "Authorization: Bearer " + ticket
)

var logins = []string{
	"", "Bearer", "Bearer ", "Bearer  \t", "bearer " + ticket, "BEARER   " + ticket + " ", "Basic " + ticket, "Bearer\t" + ticket, "Bearer\t" + ticket + " " + ticket, ticket,
	"Bearer " + ticket + " " + ticket, "Bearer another-ticket", "Bearer " + ticket + "é", "Bearer \"" + ticket + "\"", "Bearer " + ticket[1:], "Bearer another\r\n" + login, "Bearer " + ticket + "\r\nAuthorization: Bearer another",
}

var properties = []string{
	"alias", "part", "word", "blank", "solid", "punctuation", "letters", "remark", "labels", "homes", "castle", "placesByName", "scores",
	"id", "born", "seenAt", "photo", "level", "steps", "rank", "score", "warmth", "share", "depth", "friends", "badges", "position", "undeclared",
}

var values = []string{
	`""`, `"a"`, `"Linus"`, `"bad"`, `"b\nd"`, `"yes"`, `"maybe"`, `" "`, `"\t"`, `"\u00a0"`, `"\ufeff"`, `"é"`, `"a.b"`, `"~&\""`, `"語"`, `"🎉"`, `"\ud83c\udf89"`, `"\u0000"`,
	`"0b7c6a52-94DE-4e0f-9c3b-0123456789ab"`, `"0b7c6a5294de4e0f9c3b0123456789ab"`, `"0b7c6a52-94de-4e0f-9c3b-0123456789ag"`, `"{0b7c6a52-94de-4e0f-9c3b-0123456789ab}"`,
	`"2026-12-25"`, `"2024-02-29"`, `"2026-02-29"`, `"1900-02-29"`, `"2000-02-29"`, `"0000-01-01"`, `"2026-13-01"`, `"2026-04-31"`, `"2026-1-1"`, `"+026-12-25"`, `"2026-12-25,5"`,
	`"2026-12-25T09:30:00Z"`, `"2026-12-25T23:59:59.123456789+14:00"`, `"2026-12-25T09:30:00.Z"`, `"2026-12-25T09:30:00"`, `"2026-12-25T24:00:00Z"`, `"2026-12-25T09:30:60Z"`,
	`"2026-12-25T09:30:00+24:00"`, `"2026-12-25t09:30:00z"`, `"2026-12-25T09:30:00,5Z"`, `"2026-12-25T09:30:00Z\n"`,
	`"aGVsbG8="`, `"aGk="`, `"aGk"`, `"a==="`, `"===="`, `"aG=k"`, `"aG-_"`, `"aGk=\n"`, `"+/+/"`, `"\ud800"`, `"\udc00\ud800"`, `"\x"`, "\"\t\"", "\"\xff\"",
	`null`, `true`, `{}`, `[]`, `[null]`, `["a",null,"B"]`, `[[]]`, `{"a":"2026-12-25","b":"x"}`, `{"a":1.5,"b":2,"ä":1e16,"<":-0.0}`, `{"a":{"name":"n"}}`,
	`{"a":{"name":1},"b":1}`, `{"b":null,"a":1}`, `[{"street":"Main","kind":"tent"}]`, `[{"street":"Main"},{"street":"m","kind":"x"}]`, `[{"kind":"tent"}]`,
	`{"street":"Main","kind":"cave"}`, `{"street":"Main","kind":null}`, `{"street":"Ab","other":[1]}`, `{"x":3,"y":5}`, `{"x":3,"y":"5"}`, `{"x":3,"y":null}`, `{"x":3,"true":5}`,
	`0`, `-0`, `1`, `9`, `10`, `-1`, `1.0`, `1e2`, `2147483647`, `2147483648`, `-2147483648`, `-2147483649`, `9223372036854775807`, `9223372036854775808`,
	`-9223372036854775808`, `-9223372036854775809`, `18446744073709551615`, `18446744073709551616`, `1e999`, `1e-999`, `0.1`, `1e-7`, `01`, `+1`, `.5`, `NaN`, `'a'`, ``,
	`-1e999`, `Infinity`, `-Infinity`, `-300`, `-50`, `-50.000001`, `60.5`, `60.50000000000001`, `61`, `-3.14`, `-3.13999`, `-1e-300`, `1.7976931348623157e308`,
	`["0b7c6a52-94de-4e0f-9c3b-0123456789ab",null]`, `"a","alias":"b"`,
}

var bodies = []string{
	`null`, `[]`, `1`, `"a"`, `{`, `{}`, `{}{}`, ` {} `, `{"alias":1}`, `{"alias":"b1","homes":[]}`, `{"homes":[],"alias":"a","alias":"B"}`, "\ufeff{}",
	`{"alias":"Linus","homes":[],"x":` + strings.Repeat("[", 126) + strings.Repeat("]", 126) + `}`,
	`{"alias":"Linus","homes":[],"x":` + strings.Repeat("[", 127) + strings.Repeat("]", 127) + `}`,
	bodyWith(longestBody),
	bodyWith(longestBody + 1),
}

func bodyWith(length int) string {
	const start, end = `{"alias":"`, `","homes":[]}`

	return start + strings.Repeat("a", length-len(start)-len(end)) + end
}

var contentTypes = []string{
	"text/plain", "application/json", "application/json; charset=utf-8", "APPLICATION/JSON", "application/problem+json", "application/jsonx", "json", "", "text/json",
	"application/json;", "application/json, text/plain", "application/json; charset=\"utf-8\"", "é",
	"application/json ;x=1", "application/+json", "application/++json", "application/json+", "application/json+a", "application/json+a+b", "application/a+b+JSON", "application/a+json+b", "text/a+json",
	"application/json;a=\"b\\\"c\"", "application/json;a=\"\"", "application/json;a=\"\"\"", "application/json;a=\" b;c\"  ; d=e", "application/json;a=\"b\" c", "application/json;a=\"b", "application/json;a=\"b\tc\"",
	"application/json; charset=utf-8; charset=ascii", "application/json;a=b;A=c", "application/json;a=", "application/json;a=;b=c", "application/json;=a", "application/json;a", "application/json;;",
	"application/json;  a=b;", "application/json;a=b ;c=d", "application/json;a = b", "application/json;\ta=b", "application/json;a=b\"c\"", "application/json/a", "application/js on", "/json", "application/",
}

var targets = []string{
	"/players/0001", "/players/0001?cursor", "/players/0001?cursor=", "/players/0001?cursor=a", "/players/0001?cursor=abcde", "/players/0001?cursor=ABC", "/players/0001?cursor=%C3%A9%C3%A9",
	"/players/0001?cursor=abc&cursor=x", "/players/0001?cursor=x&cursor=abc", "/players/0001?&&cursor=abc&", "/players/0001?cursor=a+b", "/players/0001?cursor=a%20b", "/players/0001?cursor=ab;lang=fr",
	"/players/0001?cursor=%zz", "/players/0001?cursor=%ff%ff", "/players/0001?cursor=%e8%aa", "/players/0001?cursor=%e8%aaab", "/players/0001?cursor=%", "/players/0001?cursor=%61b", "/players/0001?%63ursor=abc",
	"/players/1?cursor=abc", "/players/00011?cursor=abc", "/players/%30001?cursor=abc", "/players/0001%0A?cursor=abc", "/players/%ff?cursor=abc", "/players/a%2Fb?cursor=abc", "/players/a+b?cursor=abc",
	"/players/%d9%a0%d9%a1%d9%a2%d9%a3?cursor=abc", "/players/?cursor=abc", "/players?cursor=abc", "/players/0001/?cursor=abc", "/players//0001?cursor=abc", "/players/../players/0001?cursor=abc",
	"/Players/0001?cursor=abc", "/%70layers/0001?cursor=abc", "/", "/players/0001?cursor=abc&lang=fr", "/players/0001?cursor=abc&lang=", "/players/0001?cursor=abc&lang=de",
	"/players/0001?cursor=abc&page=1", "/players/0001?cursor=abc&page=-1", "/players/0001?cursor=abc&page=%2B7", "/players/0001?cursor=abc&page=+7", "/players/0001?cursor=abc&page=007",
	"/players/0001?cursor=abc&page=2147483648", "/players/0001?cursor=abc&page=9223372036854775808", "/players/0001?cursor=abc&page=1.0", "/players/0001?cursor=abc&page=", "/players/0001?cursor=abc&page=1_0",
	"/players/0001?cursor=abc&page=-0", "/players/0001?cursor=a&page=x", "/players/x?cursor=a&page=-1", "/players/0001?cursor=abc&visitor=0b7c6a52-94de-4e0f-9c3b-0123456789ab", "/players/0001?cursor=abc&visitor=x",
	"/players/x?cursor=a&visitor=x", "/players/0001?cursor=abc#x", "/players/0001?cursor=abc%23x", "/players/0001#?cursor=abc", "/players/0001%23?cursor=abc", "/players/#0001?cursor=abc",
}

var traces = []string{
	"00-" + sentTrace + "-0000000000000001-00", "00-" + sentTrace + "-0000000000000000-01", "00-00000000000000000000000000000000-0000000000000001-01",
	"01-" + sentTrace + "-0000000000000001-01", "00-ABC00000000000000000000000000001-0000000000000001-01", "00-" + sentTrace + "-0000000000000001-01-x", "x",
}

var fieldsOfASlip = []string{
	`"a":1`, `"mood":"calm"`, `"mood":"loud"`, `"mood":"loud","pinned":"a"`, `"pinned":"ab"`, `"count":-9223372036854775808`, `"count":1.5`, `"tags":["a",null,""]`, `"tags":[1]`, `"place":{"name":"n"}`,
	`"place":{}`, `"place":{"name":null}`, `"remark":null`, `"remark":"a"`, `"remark":"abc"`, `"nickname":null`, `"nickname":"n"`, `"state":"other","lang":5`, `"text":null`,
	`"text":"<b>&amp;</b> \u2028\u2029 \u0007 \u0008 \u000c \" \\ / \u007f"`,
}

func request(method, target, body string, headers ...string) string {
	hasAType := slices.ContainsFunc(headers, func(header string) bool { return strings.HasPrefix(header, "Content-Type:") })
	if body != "" && !hasAType {
		headers = append(headers, "Content-Type: application/json")
	}

	if body != "" {
		headers = append(headers, fmt.Sprintf("Content-Length: %d", len(body)))
	}

	if !slices.ContainsFunc(headers, func(header string) bool { return strings.HasPrefix(header, "Authorization:") }) {
		headers = append(headers, login)
	}

	return method + " " + target + " HTTP/1.1\r\nHost: a\r\nConnection: close\r\n" + strings.Join(append(headers, ""), "\r\n") + "\r\n" + body
}

func requestsForPlayers() []string {
	requests := []string{request("PUT", player, ""), request("PUT", player, "", "Content-Type: application/json")}
	add := func(raw string) { requests = append(requests, raw) }

	for _, property := range properties {
		for _, value := range values {
			add(request("PUT", player, `{"alias":"Linus","homes":[],"`+property+`":`+value+`}`))
		}
	}

	for _, body := range bodies {
		add(request("PUT", player, body))
	}

	for _, kind := range contentTypes {
		add(request("PUT", player, smallest, "Content-Type: "+kind))
	}

	for _, target := range targets {
		add(request("PUT", target, smallest))
		add(request("PUT", target, `{"alias":1}`))
	}

	for _, method := range []string{"GET", "POST", "HEAD", "OPTIONS", "DELETE", "PATCH", "TRACE", "put", "FOO"} {
		add(request(method, player, ""))
		add(request(method, "/other", ""))
	}

	for _, sent := range traces {
		add(request("PUT", player, smallest, "Traceparent: "+sent))
	}

	for _, field := range fieldsOfASlip {
		body := strings.TrimSuffix(slip, "}") + "," + field + "}"
		add(request("POST", "/slips/open", body))
		add(request("POST", "/slips/%C3%A4%20b?lang=fr%22", body))
	}

	for _, missing := range []string{"text", "pinned", "mood", "count", "tags", "place"} {
		add(request("POST", "/slips/open", strings.Replace(slip, `"`+missing+`"`, `"x`+missing+`"`, 1)))
	}

	for _, letter := range []string{"a", "é", "🎉", " ", "/", "~"} {
		for _, length := range []int{63, 64, 65, 1_000} {
			for _, count := range []int{1, 20, 50, 90, 101} {
				texts := strings.TrimSuffix(strings.Repeat(`"x",`, count), ",")
				add(request("PUT", player, `{"alias":"Linus","homes":[],"badges":{"`+strings.Repeat(letter, length)+`":[`+texts+`]}}`))
			}
		}
	}

	return requests
}

func requestsForNotes() []string {
	note := func(text, more string) string {
		return `{"links":{"b":"2","a":"1"},"text":"` + text + `","tone":"calm"` + more + `}`
	}

	requests := []string{}

	for i, sent := range logins {
		requests = append(requests, request("POST", "/notes", note(fmt.Sprintf("login-%d", i), ""), "Authorization: "+sent))
	}

	withoutALogin := func(raw string) string { return strings.Replace(raw, login+"\r\n", "", 1) }
	withAnotherLogin := func(raw string) string { return strings.Replace(raw, ticket, "another", 1) }

	for _, raw := range []string{
		request("POST", "/notes", note("one", "")),
		request("POST", "/notes", "{"),
		request("POST", "/notes", bodyWith(longestBody+1)),
		request("POST", "/notes", "{}", "Content-Type: text/plain"),
		request("DELETE", "/notes/nobody", ""),
		request("DELETE", "/notes/%ff", ""),
		request("PUT", "/notes/nobody", ""),
		request("GET", "/authors/"+guest+"/notes/stream", ""),
		request("GET", "/authors/"+guest+"/notes?limit=x", ""),
	} {
		requests = append(requests, withoutALogin(raw), withAnotherLogin(raw))
	}

	return append(requests, []string{
		request("POST", "/notes", note(ticket, "")),
		request("GET", "/notes/"+ticket, ""),
		request("GET", "/notes/"+guest+"-one", ""),
		request("POST", "/notes", note("one", "")),
		request("POST", "/notes", note("one", `,"pages":7`)),
		request("POST", "/notes", note("two", `,"pages":null`)),
		request("POST", "/notes", note("three/ä?", `,"id":"other"`)),
		request("POST", "/notes", note("", "")),
		request("POST", "/notes", strings.Replace(note("four", ""), "calm", "loud", 1)),
		request("POST", "/notes", strings.Replace(note("four", ""), `"2"`, "null", 1)),
		request("GET", "/notes/"+guest+"-one", ""),
		request("HEAD", "/notes/"+guest+"-one", ""),
		request("GET", "/notes/"+guest+"-three%2F%C3%A4%3F", ""),
		request("GET", "/notes/%22%0A", ""),
		request("GET", "/authors/"+guest+"/notes", ""),
		request("GET", "/authors/"+guest+"/notes?limit=2", ""),
		request("GET", "/authors/"+guest+"/notes?limit=0", ""),
		request("GET", "/authors/"+guest+"/notes?limit=-1", ""),
		request("GET", "/authors/"+guest+"/notes?limit=x", ""),
		request("GET", "/authors/"+guest+"/notes?after="+guest+"-one&limit=1", ""),
		request("GET", "/authors/nobody/notes", ""),
		request("GET", "/authors//notes", ""),
		request("POST", "/authors//notes", ""),
		request("GET", "/authors///notes", ""),
		request("OPTIONS", "*", ""),
		request("DELETE", "/notes/"+guest+"-one", ""),
		request("DELETE", "/notes/"+guest+"-one", ""),
		request("PUT", "/notes/"+guest+"-one", ""),
		request("GET", "/notes", ""),
		request("POST", "/refusals", ""),
		request("POST", "/refusals?reason=invalid", ""),
		request("POST", "/refusals?reason=stale", ""),
		request("POST", "/refusals?reason=many", ""),
		request("POST", "/refusals?reason=other", ""),
		request("POST", "/refusals?reason=x", ""),
		request("HEAD", "/authors/"+guest+"/notes/stream", ""),
	}...)
}
