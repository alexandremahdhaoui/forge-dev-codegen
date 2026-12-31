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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yamltest"
)

const (
	schemas = "components schemas"
	home    = schemas + " Home properties"
	player  = schemas + " Player properties"
	slip    = schemas + " Slip properties"
	castle  = player + " castle"
	tag     = "paths /players/{tag} put parameters 0 schema"
	lang    = "paths /players/{tag} put parameters 1 schema"

	unnamed     = " inside a schema without a name, and the engine checks only a named schema, move the schema to components.schemas"
	beside      = " inside allOf, anyOf or oneOf beside a type, and the engine reads only the bound that stands beside the type, move the bound there"
	belowSchema = " below additionalProperties, allOf, anyOf or oneOf, and the engine checks only the properties of a schema, move the bound to a property"

	refPlace = "$ref: \"#/components/schemas/Place\""
	refHome  = "$ref: \"#/components/schemas/Home\""
	refBox   = "$ref: \"#/components/schemas/Box\""
)

func document(t *testing.T, name string) string {
	t.Helper()

	content, err := os.ReadFile("testdata/players/api/" + name + ".v1.yaml")
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}

func changed(t *testing.T, content, at, to string) string {
	t.Helper()

	return yamltest.ChangeAt(t, content, strings.Fields(at), to)
}

type refusal struct{ at, to, want string }

func refuses(t *testing.T, content string, cases map[string]refusal) {
	t.Helper()

	for what, tc := range cases {
		t.Run(what, func(t *testing.T) {
			_, err := restapi.Parse([]byte(changed(t, content, tc.at, tc.to)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted the refusal\n%s\ngot\n%v", tc.want, err)
			}
		})
	}
}

func TestARuleOfASchemaThatTheEngineDoesNotCheckIsRefusedByName(t *testing.T) {
	const (
		id     = player + " id"
		level  = player + " level"
		warmth = player + " warmth"
		known  = ", the engine checks byte, date, date-time and uuid on a string, int32 and int64 on an integer and double on a number"
		ignore = ", and the engine neither checks this key nor ignores it"
	)

	refuses(t, document(t, "players"), map[string]refusal{
		"an unknown format":                   {id, "type: string\nformat: email", `reading components.schemas.Player.properties.id: format is "email" on a string` + known},
		"a format of another type":            {level, "type: integer\nformat: uuid", `reading components.schemas.Player.properties.level: format is "uuid" on an integer` + known},
		"a format without a type":             {id, "format: uuid", `reading components.schemas.Player.properties.id: format is "uuid" without a type` + known},
		"an unknown format of a parameter":    {tag, "type: string\nformat: ipv4", `reading paths./players/{tag}.put.parameters.0.schema: format is "ipv4" on a string` + known},
		"an unknown format in an unnamed one": {castle, "type: object\nproperties:\n  mail:\n    type: string\n    format: email", `reading components.schemas.Player.properties.castle.properties.mail: format is "email" on a string` + known},
		"an unknown format in a choice":       {castle, "anyOf:\n  - type: string\n    format: email", `reading components.schemas.Player.properties.castle.anyOf.0: format is "email" on a string` + known},
		"an unknown format in a list":         {player + " friends items format", "email", `reading components.schemas.Player.properties.friends.items: format is "email" on a string` + known},
		"an unknown format in a map":          {player + " badges additionalProperties items format", "time", `reading components.schemas.Player.properties.badges.additionalProperties.items: format is "time" on a string` + known},
		"the length of a list":                {player + " friends maxItems", "3", `reading components.schemas.Player.properties.friends: the schema holds maxItems` + ignore},
		"an unknown key in a choice":          {castle, "type: string\nallOf:\n  - maxItems: 3", `reading components.schemas.Player.properties.castle.allOf.0: the schema holds maxItems` + ignore},
		"an unknown key in a shared one":      {"components parameters", "Page:\n  name: page\n  in: query\n  schema:\n    type: integer\n    default: 3", `reading components.parameters.Page.schema: the schema holds default` + ignore},
		"a minimum with a fraction":           {level + " minimum", "1.5", `reading property "level" of schema "Player": minimum is 1.5, and an integer property takes a whole number of 64 bits`},
		"a minimum above 64 bits":             {level + " minimum", "9223372036854775808", `reading property "level" of schema "Player": minimum is 9223372036854775808, and an integer property takes a whole number of 64 bits`},
		"a minimum in quotes":                 {level + " minimum", `"3"`, `key "properties.level.minimum" holds a text, it takes a number`},
		"a minimum of a number in quotes":     {warmth + " minimum", `"3"`, `key "properties.warmth.minimum" holds a text, it takes a number`},
		"an infinite maximum":                 {warmth + " maximum", ".inf", ".inf does not fit into JSON"},
		"a maximum that is no number":         {warmth + " maximum", ".nan", ".nan does not fit into JSON"},
		"an exclusive minimum":                {warmth + " exclusiveMinimum", "3", `reading components.schemas.Player.properties.warmth: the schema holds exclusiveMinimum` + ignore},
		"an exclusive maximum of an integer":  {level + " exclusiveMaximum", "true", `reading components.schemas.Player.properties.level: the schema holds exclusiveMaximum` + ignore},
		"a fraction above the maximum":        {warmth, "type: number\nminimum: 3.5\nmaximum: 3.25", `reading property "warmth" of schema "Player": minimum 3.5 is above maximum 3.25, no value fits`},
		"a misspelled rule":                   {id + " maxlength", "3", `reading components.schemas.Player.properties.id: the schema holds maxlength` + ignore},
		"a minimum of a text":                 {id + " minimum", "3", `reading property "id" of schema "Player": minimum is declared on a property of type string, a minimum bounds an integer or a number property only`},
		"a minimum above the maximum":         {level, "type: integer\nminimum: 3\nmaximum: 2", `reading property "level" of schema "Player": minimum 3 is above maximum 2, no value fits`},
		"a minimum above int32":               {level + " minimum", "2147483648", `reading property "level" of schema "Player": minimum 2147483648 is above maximum 2147483647, no value fits`},
		"a format in an unnamed object":       {castle, "type: object\nproperties:\n  id:\n    type: string\n    format: uuid", `reading PUT /players/{tag}: the request body property "castle" declares format` + unnamed},
		"a format beside a type":              {castle, "type: string\nallOf:\n  - type: string\n    format: uuid", `reading PUT /players/{tag}: the request body property "castle" declares format` + beside},
		"a format of a parameter in a choice": {lang, "type: string\noneOf:\n  - type: string\n    format: uuid", `reading PUT /players/{tag}: query parameter "lang" declares format` + beside},
	})
}

func TestAnAnnotationOfASchemaIsAccepted(t *testing.T) {
	described := changed(t, document(t, "players"), player+" id", "type: string\nformat: uuid\ntitle: Id\ndescription: The id\nexample: a\nexamples:\n  - a\ndeprecated: true\nx-order: 1")

	if _, err := restapi.Parse([]byte(described)); err != nil {
		t.Fatalf("an annotation was refused: %v", err)
	}
}

func TestABoundThatNobodyCanCheckIsRefusedByName(t *testing.T) {
	refuses(t, document(t, "players"), map[string]refusal{
		"an enum on a property that is not a string":  {slip + " count", "type: integer\nenum:\n  - 1\n  - 2", `reading property "count" of schema "Slip": enum is declared on a property of type integer, the engine checks an enum on a string property only`},
		"an enum value that is not a string":          {home + " kind enum 1", "7", `reading property "kind" of schema "Home": enum value 7 is not a string, every enum value of a string property is a string`},
		"a null enum value":                           {home + " kind enum 1", "null", `reading property "kind" of schema "Home": enum value null is not a string, every enum value of a string property is a string`},
		"an empty enum":                               {home + " kind enum", "[]", `reading property "kind" of schema "Home": enum is an empty list, an enum lists at least one value a request may carry`},
		"a length on a property that is not a string": {slip + " count", "type: integer\nmaxLength: 4", `reading property "count" of schema "Slip": maxLength is declared on a property of type integer, a length bounds a string property only`},
		"a negative length":                           {home + " street", "type: string\nminLength: -1", `reading property "street" of schema "Home": minLength is -1, a length counts characters and is never below zero`},
		"a minLength above the maxLength":             {player + " remark", "type:\n  - string\n  - \"null\"\npattern: \"^(?:yes|no)$\"\nminLength: 7\nmaxLength: 6", `reading property "remark" of schema "Player": minLength 7 is above maxLength 6, no value fits`},
		"an enum on an integer query parameter":       {lang, "type: integer\nenum:\n  - 1", `reading PUT /players/{tag}: query parameter "lang": enum is declared on a property of type integer, the engine checks an enum on a string property only`},
		"a query parameter that no text fits":         {lang, "type: string\nminLength: 2\nmaxLength: 1", `reading PUT /players/{tag}: query parameter "lang": minLength 2 is above maxLength 1, no value fits`},
		"a negative length of a path parameter":       {tag, "type: string\nmaxLength: -1", `reading PUT /players/{tag}: path parameter "tag": maxLength is -1, a length counts characters and is never below zero`},
		"a pattern on an integer parameter":           {tag, "type: integer\npattern: \"^a$\"", `reading PUT /players/{tag}: path parameter "tag": pattern is declared on a property of type integer, a pattern bounds a string property only`},
	})
}

func TestABoundThatNoCheckReachesIsRefusedByName(t *testing.T) {
	players := document(t, "players")

	refuses(t, players, map[string]refusal{
		"an object without a name":        {castle, "type: object\nproperties:\n  street:\n    type: string\n    pattern: \"^a$\"", `reading PUT /players/{tag}: the request body property "castle" declares pattern` + unnamed},
		"a choice":                        {castle, "anyOf:\n  - type: string\n    maxLength: 3\n  - type: \"null\"", `reading PUT /players/{tag}: the request body property "castle" declares maxLength` + unnamed},
		"the items of a list":             {castle, "type: array\nitems:\n  anyOf:\n    - type: string\n      maxLength: 3\n    - type: \"null\"", `reading PUT /players/{tag}: the request body property "castle[]" declares maxLength` + unnamed},
		"a schema that holds itself":      {home + " annex", refHome, `reading PUT /players/{tag}: the request body property "castle.annex" holds schema "Home" inside "Home", and the engine checks no bound in a schema that holds itself`},
		"allOf beside the type string":    {castle, "type: string\nallOf:\n  - pattern: \"^a$\"", `reading PUT /players/{tag}: the request body property "castle" declares pattern` + beside},
		"anyOf beside the type of a list": {castle, "type: array\nitems:\n  type: string\n  anyOf:\n    - pattern: \"^a$\"\n    - minLength: 2", `reading PUT /players/{tag}: the request body property "castle[]" declares pattern` + beside},
		"oneOf beside a query parameter":  {lang, "type: string\noneOf:\n  - enum:\n      - fr\n      - en", `reading PUT /players/{tag}: query parameter "lang" declares enum` + beside},
		"the free keys of a named schema": {schemas + " Home additionalProperties", "type: string\npattern: \"^a$\"", `reading PUT /players/{tag}: the request body holds schema "Home", which declares pattern` + belowSchema},
		"a body made only of oneOf":       {schemas + " Player", "oneOf:\n  - type: object\n    properties:\n      name:\n        type: string\n        minLength: 2", `reading PUT /players/{tag}: the request body holds schema "Player", which declares minLength` + belowSchema},
		"the values of a map":             {player + " scores additionalProperties", "type: string\nenum:\n  - a", `reading PUT /players/{tag}: the request body property "scores`},
		"the schema of the values":        {player + " placesByName additionalProperties", refHome, `reading PUT /players/{tag}: the request body property "placesByName`},
	})

	refuses(t, changed(t, players, schemas+" Name", "type: object\nproperties:\n  name:\n    type: string\n    pattern: \"^a$\""), map[string]refusal{
		"a body made only of allOf": {schemas + " Player", "allOf:\n  - $ref: \"#/components/schemas/Name\"", `reading PUT /players/{tag}: the request body holds schema "Player", which declares pattern` + belowSchema},
	})

	box := "type: object\nproperties:\n  boxes:\n    type: array\n    items:\n      " + refBox + "\n  marks:\n    type: array\n    items:\n      type: string\n      pattern: \"^a$\""

	refuses(t, changed(t, players, schemas+" Box", box), map[string]refusal{
		"a list that holds its schema": {castle, refBox, `reading PUT /players/{tag}: the request body property "castle.boxes[]" holds schema "Box" inside "Box", and the engine checks no bound in a schema that holds itself`},
	})
}

func TestAPatternOfASchemaThatNoRequestCarriesDescribesTheTextAndIsAccepted(t *testing.T) {
	described := changed(t, document(t, "notes"), schemas+" FoundNote properties noteId pattern", `"^[a-z]+$"`)

	if _, err := restapi.Parse([]byte(described)); err != nil {
		t.Fatalf("a pattern on a response was refused: %v", err)
	}
}

func TestASchemaThatHoldsItselfAndDeclaresNoBoundIsAccepted(t *testing.T) {
	recursive := changed(t, document(t, "players"), schemas+" Place properties inside", "type: array\nitems:\n  "+refPlace)

	if _, err := restapi.Parse([]byte(recursive)); err != nil {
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
		_, err := restapi.Parse([]byte(changed(t, content, player+" alias pattern", "'"+pattern+"'")))
		if err == nil || !strings.HasPrefix(err.Error(), `reading property "alias" of schema "Player": pattern `) || !strings.Contains(err.Error(), reason) {
			t.Errorf("the pattern %s was not refused for %q: %v", pattern, reason, err)
		}
	}
}

func TestANullIsRefusedByNameWhereNoValueCanBeNull(t *testing.T) {
	const (
		parameters = "paths /slips/{state} post parameters"
		orNull     = "type:\n  - string\n  - \"null\""
	)

	refuses(t, document(t, "players"), map[string]refusal{
		"a path parameter":                {parameters + " 0 schema", orNull, `reading POST /slips/{state}: path parameter "state" allows null, a url cannot carry null`},
		"a required query parameter":      {parameters + " 1", "name: lang\nin: query\nrequired: true\nschema:\n  type:\n    - string\n    - \"null\"", `reading POST /slips/{state}: required query parameter "lang" allows null, a url cannot carry null, remove required and leave the parameter out instead`},
		"an enum that does not list null": {slip + " mood enum 2", "", `reading property "mood" of schema "Slip": the type allows null and enum does not list null, add null to enum or remove it from the type`},
		"an enum that lists only null":    {slip + " mood enum", "- null", `reading property "mood" of schema "Slip": enum is an empty list, an enum lists at least one value a request may carry`},
		"a schema that becomes a type":    {schemas + " Home type", "- object\n- \"null\"", `reading schema "Home": a type is never null, allow null on the property that uses the type`},
		"a type list with two types":      {slip + " count type", "- \"null\"\n- integer\n- string", `reading property "count" of schema "Slip": type lists integer and string, a property holds one type and null`},
	})
}

func TestAParameterThatNoHandlerCanReadIsRefusedByName(t *testing.T) {
	const (
		list   = "paths /authors/{author}/notes get"
		limit  = list + " parameters 2"
		drafts = "paths /drafts"
	)

	refuses(t, document(t, "notes"), map[string]refusal{
		"a boolean":                        {limit + " schema type", "boolean", `query parameter "limit" must be a string or an integer`},
		"a query parameter twice":          {limit + " name", "after", `query parameter "after" is declared twice`},
		"a path parameter twice":           {limit, "name: author\nin: path\nrequired: true\nschema:\n  type: integer", `path parameter "author" is declared twice`},
		"one name in path and in query":    {limit + " name", "author", "is declared both in path and in query"},
		"a name that is no name in Rust":   {limit + " name", "1st", `reading query parameter "1st"`},
		"a header":                         {limit, "name: X-Trace\nin: header\nschema:\n  type: string", `header parameter "X-Trace" is not generated, a parameter stands in path or in query`},
		"a header of an answer":            {list + " responses 200 headers", "X-Trace:\n  schema:\n    type: string", `the 200 response declares the header "X-Trace", the engine generates no response header`},
		"a path that shares its content":   {drafts, "$ref: \"#/components/pathItems/Drafts\"", `reading the path "/drafts": it holds $ref, write each operation below the path`},
		"a path that shares parameters":    {drafts, "parameters:\n  - name: lang\n    in: query\n    schema:\n      type: string", `reading the path "/drafts": it holds parameters, write the parameters in each operation of the path`},
		"a schema that is only a name":     {schemas + " Alias", "$ref: \"#/components/schemas/Note\"", `reading schema "Alias": it only refers to "#/components/schemas/Note", name that schema where "Alias" is used`},
		"a login that is not a bearer":     {"paths /notes post x-auth", "basic", `x-auth is "basic"`},
		"two operations with one function": {"paths /notes/{noteId} delete operationId", "find_note", "find_note"},
	})
}

func TestAnOperationThatTheServerCannotAnswerIsRefusedByName(t *testing.T) {
	const (
		note   = "paths /notes/{noteId}"
		found  = note + " get responses 200 content application/json schema"
		stream = "paths /authors/{author}/notes/stream"
		text   = schemas + " WriteNoteRequest properties text"
	)

	content := document(t, "notes")

	refuses(t, content, map[string]refusal{
		"no path":                            {"paths", "{}", "reading the OpenAPI paths: there are none"},
		"an operation without a name":        {note + " get operationId", "", "reading GET /notes/{noteId}: operationId is required, layout.calls names the operation by it"},
		"a path parameter without an entry":  {note + " get parameters", "", `path parameter "noteId" is not declared`},
		"a stream of a POST":                 {stream + " get", "=> post", "it answers text/event-stream, and only a GET operation answers a stream"},
		"a stream with a body":               {stream + " get requestBody", "content:\n  application/json:\n    schema:\n      $ref: \"#/components/schemas/Note\"", "an operation that answers a stream takes no request body"},
		"an operation without an answer":     {note + " delete responses 204", "=> 404", "reading DELETE /notes/{noteId}: a 2xx response is required"},
		"an answer without a named schema":   {found, "type: string", "reading GET /notes/{noteId}: the 200 response must $ref a component schema"},
		"an answer with an unknown schema":   {found, "$ref: \"#/components/schemas/Missing\"", `resolving "#/components/schemas/Missing": no such schema`},
		"an answer of another document":      {found, "$ref: \"other.yaml#/Note\"", `resolving "other.yaml#/Note": only #/components/schemas refs are supported`},
		"an answer with two contents":        {note + " get responses 200 content text/plain", "schema:\n  type: string", "the 200 response has the content application/json and text/plain, the engine writes one content"},
		"a request body without a schema":    {"paths /notes post requestBody content application/json schema", "type: string", "reading POST /notes: the request body must $ref a component schema"},
		"a list without items":               {schemas + " NoteList properties notes items", "", "an array needs items"},
		"a schema that is no object":         {schemas + " Tag", "type: string", `reading schema "Tag": only object schemas become types, got "string"`},
		"a pattern with a control character": {text + " pattern", `"a\u0001"`, `a control character, write its escape such as \n`},
		"a pattern that ends with an escape": {text + " pattern", `'a\'`, `a \ at its end`},
		"a pattern with an octal escape":     {text + " pattern", `'\01'`, `the escape \0 before a digit`},
		"a pattern with a bare property":     {text + " pattern", `'\pL'`, `the escape \p without a name in braces`},
	})

	if _, err := restapi.Parse([]byte(changed(t, content, "paths", ""))); err == nil || !strings.Contains(err.Error(), "reading the OpenAPI paths: there are none") {
		t.Errorf("a document without the key paths gives %v", err)
	}
}

func TestASecondDocumentIsRefused(t *testing.T) {
	const minimal = "paths:\n  /a:\n    get:\n      operationId: getA\n      responses:\n        \"204\":\n          description: Done\n"

	if _, err := restapi.Parse([]byte(minimal)); err != nil {
		t.Fatalf("one document is refused: %v", err)
	}

	if _, err := restapi.Parse([]byte(minimal + "---\nplant: true\n")); err == nil || !strings.Contains(err.Error(), "the file holds a second document after ---") {
		t.Fatalf("a second document gives %v", err)
	}
}

func TestAKeyThatMovedToTheControllerFileIsRefusedNamingItsNewPlace(t *testing.T) {
	refuses(t, document(t, "notes"), map[string]refusal{
		"x-controller": {"paths /notes post x-controller", "note", "controllers.yaml"},
		"x-ports":      {"paths /notes post x-ports", "- Clock", "controllers.yaml"},
		"x-stream":     {"paths /authors/{author}/notes/stream get x-stream", "from: Note\nkey: id\nadapters:\n  - memory", "controllers.yaml"},
		"x-store":      {schemas + " WriteNoteRequest x-store", "key: text", "controllers.yaml"},
		"x-secret":     {schemas + " WriteNoteRequest properties text x-secret", "true", "controllers.yaml"},
	})
}

const (
	sharedParameters = `NoteId:
  name: noteId
  in: path
  required: true
  schema:
    type: string
Author:
  $ref: "#/components/parameters/Writer"
Writer:
  name: author
  in: path
  required: true
  schema:
    type: string
`
	sharedBodies = `NewNote:
  content:
    application/json:
      schema:
        $ref: "#/components/schemas/WriteNoteRequest"
`
	sharedResponses = `Refused:
  description: Refused
Notes:
  description: The notes of one author
  content:
    application/json:
      schema:
        $ref: "#/components/schemas/NoteList"
`
)

func sharedForm(t *testing.T) string {
	t.Helper()

	content := document(t, "notes")

	for _, part := range [][2]string{
		{"paths /notes/{noteId} get parameters 0", "$ref: \"#/components/parameters/NoteId\""},
		{"paths /authors/{author}/notes get parameters 0", "$ref: \"#/components/parameters/Author\""},
		{"paths /notes post requestBody", "$ref: \"#/components/requestBodies/NewNote\""},
		{"paths /notes post responses 400", "$ref: \"#/components/responses/Refused\""},
		{"paths /authors/{author}/notes get responses 200", "$ref: \"#/components/responses/Notes\""},
		{"components parameters", sharedParameters},
		{"components requestBodies", sharedBodies},
		{"components responses", sharedResponses},
	} {
		content = changed(t, content, part[0], part[1])
	}

	return content
}

func TestAReferenceToASharedComponentIsRefusedByNameWhenItsTargetCannotBeRead(t *testing.T) {
	refuses(t, sharedForm(t), map[string]refusal{
		"a request body that does not exist":    {"paths /notes post requestBody $ref", `"#/components/requestBodies/Missing"`, `resolving "#/components/requestBodies/Missing" of the request body: no such component`},
		"an answer that does not exist":         {"paths /authors/{author}/notes get responses 200 $ref", `"#/components/responses/Missing"`, `resolving "#/components/responses/Missing" of the 200 response: no such component`},
		"an error response that does not exist": {"paths /notes post responses 400 $ref", `"#/components/responses/Missing"`, `resolving "#/components/responses/Missing" of the 400 response: no such component`},
		"a parameter that does not exist":       {"paths /notes/{noteId} get parameters 0 $ref", `"#/components/parameters/Missing"`, `resolving "#/components/parameters/Missing" of a parameter: no such component`},
		"a request body that names a response":  {"paths /notes post requestBody $ref", `"#/components/responses/Notes"`, `resolving "#/components/responses/Notes" of the request body: only #/components/requestBodies refs are supported`},
		"a parameter that comes back to itself": {"components parameters Author $ref", `"#/components/parameters/Author"`, `resolving "#/components/parameters/Author" of a parameter: the reference comes back to itself`},
	})
}
