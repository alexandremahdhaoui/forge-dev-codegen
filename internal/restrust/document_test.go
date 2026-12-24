// Copyright 2024 Alexandre Mahdhaoui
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

package restrust_test

import (
	"os"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
)

const (
	castle      = "        castle:\n          $ref: \"#/components/schemas/Home\"\n"
	langSchema  = "            type: string\n            enum: [fr, en]\n"
	tagSchema   = "            type: string\n            pattern: \"^\\\\d{4}$\"\n"
	aliasBounds = "          pattern: \"^[A-Za-z]+$\"\n"
	homeKind    = "        kind:\n          type: string\n          enum: [house, tent]\n"
	unnamed     = " inside a schema without a name, and the engine checks only a named schema, move the schema to components.schemas"
	beside      = " inside allOf, anyOf or oneOf beside a type, and the engine reads only the bound that stands beside the type, move the bound there"
	belowSchema = " below additionalProperties, allOf, anyOf or oneOf, and the engine checks only the properties of a schema, move the bound to a property"
)

func document(t *testing.T, name string) string {
	t.Helper()

	content, err := os.ReadFile("testdata/players/api/" + name + ".v1.yaml")
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}

func changed(t *testing.T, content, old, replacement string) string {
	t.Helper()

	if !strings.Contains(content, old) {
		t.Fatalf("the document does not hold %q", old)
	}

	return strings.Replace(content, old, replacement, 1)
}

type refusal struct{ old, replacement, want string }

func refuses(t *testing.T, name string, cases map[string]refusal) {
	t.Helper()

	content := document(t, name)

	for what, tc := range cases {
		t.Run(what, func(t *testing.T) {
			_, err := restrust.Parse([]byte(changed(t, content, tc.old, tc.replacement)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted the refusal\n%s\ngot\n%v", tc.want, err)
			}
		})
	}
}

func TestABoundThatNobodyCanCheckIsRefusedByName(t *testing.T) {
	refuses(t, "players", map[string]refusal{
		"an enum on a property that is not a string":  {"count: { type: [integer, \"null\"] }", "count: { type: integer, enum: [1, 2] }", `reading property "count" of schema "Slip": enum is declared on a property of type integer, the engine checks an enum on a string property only`},
		"an enum value that is not a string":          {homeKind, strings.Replace(homeKind, "tent", "7", 1), `reading property "kind" of schema "Home": enum value 7 is not a string, every enum value of a string property is a string`},
		"a null enum value":                           {homeKind, strings.Replace(homeKind, "tent", "null", 1), `reading property "kind" of schema "Home": enum value null is not a string, every enum value of a string property is a string`},
		"an empty enum":                               {homeKind, strings.Replace(homeKind, "house, tent", "", 1), `reading property "kind" of schema "Home": enum is an empty list, an enum lists at least one value a request may carry`},
		"a length on a property that is not a string": {"count: { type: [integer, \"null\"] }", "count: { type: integer, maxLength: 4 }", `reading property "count" of schema "Slip": maxLength is declared on a property of type integer, a length bounds a string property only`},
		"a negative length":                           {"          minLength: 2\n          pattern: \"^[A-Z]\"\n", "          minLength: -1\n", `reading property "street" of schema "Home": minLength is -1, a length counts characters and is never below zero`},
		"a minLength above the maxLength":             {"          maxLength: 2\n", "          minLength: 7\n          maxLength: 6\n", `reading property "remark" of schema "Player": minLength 7 is above maxLength 6, no value fits`},
		"an enum on an integer query parameter":       {langSchema, "            type: integer\n            enum: [1]\n", `reading PUT /players/{tag}: query parameter "lang": enum is declared on a property of type integer, the engine checks an enum on a string property only`},
		"a query parameter that no text fits":         {langSchema, "            type: string\n            minLength: 2\n            maxLength: 1\n", `reading PUT /players/{tag}: query parameter "lang": minLength 2 is above maxLength 1, no value fits`},
		"a negative length of a path parameter":       {tagSchema, "            type: string\n            maxLength: -1\n", `reading PUT /players/{tag}: path parameter "tag": maxLength is -1, a length counts characters and is never below zero`},
		"a pattern on an integer parameter":           {tagSchema, "            type: integer\n            pattern: \"^a$\"\n", `reading PUT /players/{tag}: path parameter "tag": pattern is declared on a property of type integer, a pattern bounds a string property only`},
	})
}

func TestABoundThatNoCheckReachesIsRefusedByName(t *testing.T) {
	refuses(t, "players", map[string]refusal{
		"an object without a name":        {castle, "        castle:\n          type: object\n          properties:\n            street:\n              type: string\n              pattern: \"^a$\"\n", `reading PUT /players/{tag}: the request body property "castle" declares pattern` + unnamed},
		"a choice":                        {castle, "        castle:\n          anyOf:\n            - type: string\n              maxLength: 3\n            - type: \"null\"\n", `reading PUT /players/{tag}: the request body property "castle" declares maxLength` + unnamed},
		"the items of a list":             {castle, "        castle:\n          type: array\n          items:\n            anyOf:\n              - type: string\n                maxLength: 3\n              - type: \"null\"\n", `reading PUT /players/{tag}: the request body property "castle[]" declares maxLength` + unnamed},
		"a schema that holds itself":      {homeKind, homeKind + "        annex:\n          $ref: \"#/components/schemas/Home\"\n", `reading PUT /players/{tag}: the request body property "castle.annex" holds schema "Home" inside "Home", and the engine checks no bound in a schema that holds itself`},
		"a list that holds its schema":    {castle, "        castle:\n          $ref: \"#/components/schemas/Box\"\n    Box:\n      type: object\n      properties:\n        boxes:\n          type: array\n          items:\n            $ref: \"#/components/schemas/Box\"\n        marks:\n          type: array\n          items:\n            type: string\n            pattern: \"^a$\"\n    Former:\n      type: object\n      properties:\n", `reading PUT /players/{tag}: the request body property "castle.boxes[]" holds schema "Box" inside "Box", and the engine checks no bound in a schema that holds itself`},
		"allOf beside the type string":    {castle, "        castle:\n          type: string\n          allOf:\n            - pattern: \"^a$\"\n", `reading PUT /players/{tag}: the request body property "castle" declares pattern` + beside},
		"anyOf beside the type of a list": {castle, "        castle:\n          type: array\n          items:\n            type: string\n            anyOf:\n              - pattern: \"^a$\"\n              - minLength: 2\n", `reading PUT /players/{tag}: the request body property "castle[]" declares pattern` + beside},
		"oneOf beside a query parameter":  {langSchema, "            type: string\n            oneOf:\n              - enum: [fr, en]\n", `reading PUT /players/{tag}: query parameter "lang" declares enum` + beside},
		"the free keys of a named schema": {"    Home:\n      type: object\n", "    Home:\n      type: object\n      additionalProperties:\n        type: string\n        pattern: \"^a$\"\n", `reading PUT /players/{tag}: the request body holds schema "Home", which declares pattern` + belowSchema},
		"a body made only of allOf":       {"    Player:\n      type: object\n", "    Player:\n      allOf:\n        - $ref: \"#/components/schemas/Name\"\n    Name:\n      type: object\n      properties:\n        name:\n          type: string\n          pattern: \"^a$\"\n    Former:\n      type: object\n", `reading PUT /players/{tag}: the request body holds schema "Player", which declares pattern` + belowSchema},
		"a body made only of oneOf":       {"    Player:\n      type: object\n", "    Player:\n      oneOf:\n        - type: object\n          properties:\n            name:\n              type: string\n              minLength: 2\n    Former:\n      type: object\n", `reading PUT /players/{tag}: the request body holds schema "Player", which declares minLength` + belowSchema},
		"the values of a map":             {"additionalProperties: { type: number }", "additionalProperties: { type: string, enum: [a] }", `reading PUT /players/{tag}: the request body property "scores`},
		"the schema of the values":        {"additionalProperties: { $ref: \"#/components/schemas/Place\" }", "additionalProperties: { $ref: \"#/components/schemas/Home\" }", `reading PUT /players/{tag}: the request body property "placesByName`},
	})
}

func TestAPatternOfASchemaThatNoRequestCarriesDescribesTheTextAndIsAccepted(t *testing.T) {
	described := changed(t, document(t, "notes"), "        noteId: { type: string }", "        noteId: { type: string, pattern: \"^[a-z]+$\" }")

	if _, err := restrust.Parse([]byte(described)); err != nil {
		t.Fatalf("a pattern on a response was refused: %v", err)
	}
}

func TestASchemaThatHoldsItselfAndDeclaresNoBoundIsAccepted(t *testing.T) {
	recursive := changed(t, document(t, "players"), "properties: { name: { type: string } }", "properties: { name: { type: string }, inside: { type: array, items: { $ref: \"#/components/schemas/Place\" } } }")

	if _, err := restrust.Parse([]byte(recursive)); err != nil {
		t.Fatalf("a schema that holds itself was refused: %v", err)
	}
}

func TestAPatternThatRustCannotRunLikeJavaScriptIsRefusedByNameAtGeneration(t *testing.T) {
	content := document(t, "players")

	for pattern, reason := range map[string]string{
		`^(?=a)`:       "a look ahead",
		`^(?!a)`:       "a look ahead",
		`(?<=a)b`:      "a look behind",
		`(?<!a)b`:      "a look behind",
		`(a)\1`:        "a back reference",
		`(?<n>a)\k<n>`: "a back reference",
		`\bword\b`:     "a word boundary",
		`\Bword`:       "a word boundary",
		`(?i:a)`:       "the group (?i",
		`[^\D]`:        `\D inside a character class`,
		`[]a]`:         "an empty character class",
		`[\d-z]`:       "a range that starts or ends with a set of characters",
		`[a`:           "a character class without its end",
		`a{,3}`:        `{ that starts no count, write \{`,
		`a}`:           `} that closes nothing, write \}`,
		`a]`:           `] that closes nothing, write \]`,
		`\p{Nope}`:     `\p{Nope}`,
		`\p{Cs}`:       `\p{Cs}, the surrogates`,
		`\cA`:          `the escape \c`,
		`\a`:           `the escape \a`,
		`\u{110000}`:   `the escape \u`,
		`\ud83d`:       `the escape \u`,
		`\x4`:          `the escape \x`,
		`a\`:           `a \ at its end`,
		`(a`:           "missing closing )",
		`a**`:          "invalid nested repetition operator",
		`a{1001}`:      "invalid repeat count",
	} {
		_, err := restrust.Parse([]byte(changed(t, content, aliasBounds, "          pattern: '"+pattern+"'\n")))
		if err == nil || !strings.HasPrefix(err.Error(), `reading property "alias" of schema "Player": pattern `) || !strings.Contains(err.Error(), reason) {
			t.Errorf("the pattern %s was not refused for %q: %v", pattern, reason, err)
		}
	}
}

func TestANullIsRefusedByNameWhereNoValueCanBeNull(t *testing.T) {
	mood := "mood: { type: [string, \"null\"], enum: [calm, very-loud, null] }"

	refuses(t, "players", map[string]refusal{
		"a path parameter":                {"{ name: state, in: path, required: true, schema: { type: string } }", "{ name: state, in: path, required: true, schema: { type: [string, \"null\"] } }", `reading POST /slips/{state}: path parameter "state" allows null, a url cannot carry null`},
		"a required query parameter":      {"{ name: lang, in: query, schema: { type: string } }", "{ name: lang, in: query, required: true, schema: { type: [string, \"null\"] } }", `reading POST /slips/{state}: required query parameter "lang" allows null, a url cannot carry null, remove required and leave the parameter out instead`},
		"an enum that does not list null": {mood, strings.Replace(mood, ", null]", "]", 1), `reading property "mood" of schema "Slip": the type allows null and enum does not list null, add null to enum or remove it from the type`},
		"an enum that lists only null":    {mood, strings.Replace(mood, "calm, very-loud, ", "", 1), `reading property "mood" of schema "Slip": enum is an empty list, an enum lists at least one value a request may carry`},
		"a schema that becomes a type":    {"    Home:\n      type: object\n", "    Home:\n      type: [object, \"null\"]\n", `reading schema "Home": a type is never null, allow null on the property that uses the type`},
		"a type list with two types":      {"count: { type: [integer, \"null\"] }", "count: { type: [\"null\", integer, string] }", `reading property "count" of schema "Slip": type lists integer and string, a property holds one type and null`},
	})
}

func TestAParameterThatNoHandlerCanReadIsRefusedByName(t *testing.T) {
	limit := "        - { name: limit, in: query, schema: { type: integer } }"

	refuses(t, "notes", map[string]refusal{
		"a boolean":                        {limit, strings.Replace(limit, "integer", "boolean", 1), `query parameter "limit" must be a string or an integer`},
		"a query parameter twice":          {limit, strings.Replace(limit, "limit", "after", 1), `query parameter "after" is declared twice`},
		"a path parameter twice":           {limit, "        - { name: author, in: path, required: true, schema: { type: integer } }", `path parameter "author" is declared twice`},
		"one name in path and in query":    {limit, strings.Replace(limit, "limit", "author", 1), "is declared both in path and in query"},
		"a name that is no name in Rust":   {limit, strings.Replace(limit, "limit", "1st", 1), `reading query parameter "1st"`},
		"a header":                         {limit, "        - { name: X-Trace, in: header, schema: { type: string } }", `header parameter "X-Trace" is not generated, a parameter stands in path or in query`},
		"a header of an answer":            {"          description: The notes of one author\n", "          description: The notes of one author\n          headers: { X-Trace: { schema: { type: string } } }\n", `the 200 response declares the header "X-Trace", the engine generates no response header`},
		"a path that shares its content":   {"components:\n", "  /drafts:\n    $ref: \"#/components/pathItems/Drafts\"\ncomponents:\n", `reading the path "/drafts": it holds $ref, write each operation below the path`},
		"a path that shares parameters":    {"components:\n", "  /drafts:\n    parameters:\n      - { name: lang, in: query, schema: { type: string } }\ncomponents:\n", `reading the path "/drafts": it holds parameters, write the parameters in each operation of the path`},
		"a schema that is only a name":     {"    Spec: { type: object, properties: {} }\n", "    Alias: { $ref: \"#/components/schemas/Note\" }\n", `reading schema "Alias": it only refers to "#/components/schemas/Note", name that schema where "Alias" is used`},
		"a login that is not a bearer":     {"x-auth: bearer", "x-auth: basic", `x-auth is "basic"`},
		"two operations with one function": {"operationId: dropNote", "operationId: find_note", "find_note"},
	})
}

func TestAnOperationThatTheServerCannotAnswerIsRefusedByName(t *testing.T) {
	const (
		found  = "              schema: { $ref: \"#/components/schemas/FoundNote\" }\n"
		writes = "            schema: { $ref: \"#/components/schemas/WriteNoteRequest\" }\n"
		stream = "/authors/{author}/notes/stream:\n    get:\n"
		notes  = "        notes: { type: array, items: { $ref: \"#/components/schemas/Note\" } }\n"
	)

	content := document(t, "notes")

	refuses(t, "notes", map[string]refusal{
		"no path":                            {content[strings.Index(content, "paths:\n"):strings.Index(content, "components:\n")], "", "reading the OpenAPI paths: there are none"},
		"an operation without a name":        {"      operationId: findNote\n", "", "reading GET /notes/{noteId}: operationId is required, layout.calls names the operation by it"},
		"a path parameter without an entry":  {"      operationId: findNote\n      parameters:\n        - { name: noteId, in: path, required: true, schema: { type: string } }\n", "      operationId: findNote\n", `path parameter "noteId" is not declared`},
		"a stream of a POST":                 {stream, strings.Replace(stream, "get:", "post:", 1), "it answers text/event-stream, and only a GET operation answers a stream"},
		"a stream with a body":               {"      operationId: watchNotes\n", "      operationId: watchNotes\n      requestBody:\n        content:\n          application/json:\n            schema:\n              $ref: \"#/components/schemas/Note\"\n", "an operation that answers a stream takes no request body"},
		"an operation without an answer":     {"        \"204\": { description: The note is gone }\n", "        \"404\": { description: No note }\n", "reading DELETE /notes/{noteId}: a 2xx response is required"},
		"an answer without a named schema":   {found, "              schema:\n                type: string\n", "reading GET /notes/{noteId}: the 200 response must $ref a component schema"},
		"an answer with an unknown schema":   {found, "              schema:\n                $ref: \"#/components/schemas/Missing\"\n", `resolving "#/components/schemas/Missing": no such schema`},
		"an answer of another document":      {found, "              schema:\n                $ref: \"other.yaml#/Note\"\n", `resolving "other.yaml#/Note": only #/components/schemas refs are supported`},
		"an answer with two contents":        {found, found + "            text/plain:\n              schema:\n                type: string\n", "the 200 response has the content application/json and text/plain, the engine writes one content"},
		"a request body without a schema":    {writes, "            schema:\n              type: string\n", "reading POST /notes: the request body must $ref a component schema"},
		"a list without items":               {notes, "        notes:\n          type: array\n", "an array needs items"},
		"a schema that is no object":         {"    Spec: { type: object, properties: {} }\n", "    Tag:\n      type: string\n", `reading schema "Tag": only object schemas become types, got "string"`},
		"a pattern with a control character": {"text: { type: string, minLength: 1 }", "text: { type: string, pattern: \"a\\u0001\" }", `a control character, write its escape such as \n`},
		"a pattern that ends with an escape": {"text: { type: string, minLength: 1 }", "text: { type: string, pattern: 'a\\' }", `a \ at its end`},
		"a pattern with an octal escape":     {"text: { type: string, minLength: 1 }", "text: { type: string, pattern: '\\01' }", `the escape \0 before a digit`},
		"a pattern with a bare property":     {"text: { type: string, minLength: 1 }", "text: { type: string, pattern: '\\pL' }", `the escape \p without a name in braces`},
	})
}

func TestAKeyThatMovedToTheControllerFileIsRefusedNamingItsNewPlace(t *testing.T) {
	refuses(t, "notes", map[string]refusal{
		"x-controller": {"      x-auth: bearer\n", "      x-auth: bearer\n      x-controller: note\n", "controllers.yaml"},
		"x-ports":      {"      x-auth: bearer\n", "      x-auth: bearer\n      x-ports: [Clock]\n", "controllers.yaml"},
		"x-stream":     {"      operationId: watchNotes\n", "      operationId: watchNotes\n      x-stream: { from: Note, key: id, adapters: [memory] }\n", "controllers.yaml"},
		"x-store":      {"    WriteNoteRequest:\n      type: object\n", "    WriteNoteRequest:\n      type: object\n      x-store: { key: text }\n", "controllers.yaml"},
		"x-secret":     {"text: { type: string, minLength: 1 }", "text: { type: string, minLength: 1, x-secret: true }", "controllers.yaml"},
	})
}

const sharedParts = `components:
  parameters:
    NoteId: { name: noteId, in: path, required: true, schema: { type: string } }
    Author: { $ref: "#/components/parameters/Writer" }
    Writer: { name: author, in: path, required: true, schema: { type: string } }
  requestBodies:
    NewNote:
      content:
        application/json:
          schema: { $ref: "#/components/schemas/WriteNoteRequest" }
  responses:
    Refused: { description: Refused }
    Notes:
      description: The notes of one author
      content:
        application/json:
          schema: { $ref: "#/components/schemas/NoteList" }
`

func sharedForm(t *testing.T) string {
	t.Helper()

	content := document(t, "notes")
	for _, part := range [][2]string{
		{"        - { name: noteId, in: path, required: true, schema: { type: string } }", "        - $ref: \"#/components/parameters/NoteId\""},
		{"        - { name: author, in: path, required: true, schema: { type: string } }", "        - $ref: \"#/components/parameters/Author\""},
		{"      requestBody:\n        content:\n          application/json:\n            schema: { $ref: \"#/components/schemas/WriteNoteRequest\" }", "      requestBody: { $ref: \"#/components/requestBodies/NewNote\" }"},
		{"        \"422\": { description: Refused }", "        \"422\": { $ref: \"#/components/responses/Refused\" }"},
		{"        \"200\":\n          description: The notes of one author\n          content:\n            application/json:\n              schema: { $ref: \"#/components/schemas/NoteList\" }", "        \"200\": { $ref: \"#/components/responses/Notes\" }"},
		{"components:\n", sharedParts},
	} {
		content = changed(t, content, part[0], part[1])
	}

	return content
}

func TestAReferenceToASharedComponentIsRefusedByNameWhenItsTargetCannotBeRead(t *testing.T) {
	content := sharedForm(t)

	for what, tc := range map[string]refusal{
		"a request body that does not exist":    {"requestBodies/NewNote", "requestBodies/Missing", `resolving "#/components/requestBodies/Missing" of the request body: no such component`},
		"an answer that does not exist":         {"responses/Notes", "responses/Missing", `resolving "#/components/responses/Missing" of the 200 response: no such component`},
		"an error response that does not exist": {"responses/Refused", "responses/Missing", `resolving "#/components/responses/Missing" of the 422 response: no such component`},
		"a parameter that does not exist":       {"parameters/NoteId", "parameters/Missing", `resolving "#/components/parameters/Missing" of a parameter: no such component`},
		"a request body that names a response":  {"requestBodies/NewNote", "responses/Notes", `resolving "#/components/responses/Notes" of the request body: only #/components/requestBodies refs are supported`},
		"a parameter that comes back to itself": {"parameters/Writer", "parameters/Author", `resolving "#/components/parameters/Author" of a parameter: the reference comes back to itself`},
	} {
		t.Run(what, func(t *testing.T) {
			_, err := restrust.Parse([]byte(changed(t, content, tc.old, tc.replacement)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted the refusal\n%s\ngot\n%v", tc.want, err)
			}
		})
	}
}
