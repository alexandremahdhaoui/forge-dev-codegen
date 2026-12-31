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

package controllers_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yamltest"
)

func TestAMistakeIsRefusedByName(t *testing.T) {
	const (
		clock  = "controllers/Friend/ports/4"
		friend = "controllers/Friend/methods"
		chats  = "stores/ChatStore"
		lookup = "stores/ChatStore/lookups/0"
		passes = "stores/PassStore"
	)

	for name, test := range map[string]struct{ at, to, want string }{
		"an unknown block":                      {"handlers", "{}", `unknown key "handlers", the keys are controllers, errors, login, reconcilers, settings, stores, types`},
		"reconcilers in a Rust program":         {"reconcilers", "- object: Website", `reconcilers: only a Go program has reconcilers, because no generator writes them in another language`},
		"an empty block":                        {"errors", "{}", `errors is empty, leave the key out`},
		"a setting without a description":       {"settings/noteDir/description", "", `setting "noteDir": it has no description`},
		"a default of an unknown setting":       {"settings/noteDir/default", `"{house}/notes"`, `settings: checking the parameters: `},
		"a home directory without HOME":         {"settings/homeDir", "type: string\nformat: directory\ndescription: a", `setting "homeDir": it needs x-env: HOME, the usual path of the config file starts with the home directory`},
		"a home directory that changes nothing": {"settings/homeDir", "type: string\nformat: directory\nx-env: HOME\ndescription: Home directory of the user", `setting "homeDir": the generator adds the same setting itself, so remove it`},
		"a config file with another key":        {"settings/configFile", "type: string\ndefault: a", `setting "configFile": unknown key "type", the keys are default`},
		"a config file without a path":          {"settings/configFile", "{}", `setting "configFile": it names no default, remove the line to keep the usual path`},
		"a second config file":                  {"settings/file", "type: string\nformat: config-file\ndescription: a", `setting "file": format "config-file" generates nothing, the formats are directory, duration, program`},
		"a config file below an unknown name":   {"settings/configFile", `default: "{house}/a"`, `settings: checking the parameters: mapping key "configFile": default "{house}/a" names "house"`},
		"a setting that is a file":              {"settings/noteDir/format", "file", `setting "noteDir": format "file" generates nothing, the formats are directory, duration, program`},
		"a setting with a short flag":           {"settings/noteDir/shortFlag", "n", `setting "noteDir": it carries shortFlag, and only a parameter in the file of the commands has a short flag`},
		"a type name in lower case":             {"types/Note", "=> note", `type "note": the name starts with an upper case letter`},
		"a type name of the generator":          {"types/Subject", "id: string", `type "Subject": the name is reserved`},
		"a type name of Rust":                   {"types/Vec", "id: string", `type "Vec": the name already has a meaning in Rust`},
		"a type without a field":                {"types/AcceptRequest", "{}", `type "AcceptRequest": it holds {}, a type takes a map from a field to its type`},
		"a field with an unknown word":          {"types/Finding/line", "int", `type "Finding": field "line": "int" is not a type, a type is one of string, integer, number, boolean, bytes or a name below types`},
		"a field with an unknown type":          {"types/Finding/mood", "Mod", `type "Finding": field "mood": Mod is not a type, the types are AcceptRequest, Chat`},
		"a field with an unknown wrapper":       {"types/OpenChat/memberAccountIds/list", "=> array", `field "memberAccountIds": unknown key "array", the keys are list, map, optional`},
		"a field that may be null three times":  {"types/OpenChat/memberAccountIds", "optional:\n  optional:\n    optional: string", `optional stands three times`},
		"a field that is not camel case":        {"types/OpenChat/memberAccountIds", "=> member_account_ids", `field "member_account_ids": the name is not camel case`},
		"two fields with one name in Rust":      {"types/Finding", "lineNo: integer\nlineNO: integer\npath: string", `type "Finding": "lineNO" and "lineNo" both have the name line_no in Rust`},
		"a type that holds itself":              {"types/Note/next", "optional: Note", `type "Note": it holds itself through Note, Note, put a list or a map in between`},
		"an enum beside a field":                {"types/Mood/a", "string", `type "Mood": it carries enum and fields`},
		"an enum with one variant twice":        {"types/Mood/enum/1", "Calm", `type "Mood": the values "calm" and "Calm" both give the Rust variant Calm`},
		"an enum without a list":                {"types/Mood/enum", "calm", `type "Mood": its enum holds "calm", enum takes a list of texts`},
		"an enum value without a letter":        {"types/Mood/enum/1", `"7"`, `type "Mood": the value "7" gives no name of a Rust variant`},
		"a secret that is false":                {"types/Pass/code/x-secret", "false", `field "code": x-secret is false, the only value is true`},
		"a secret number":                       {"types/Pass/code/type", "integer", `field "code": x-secret and format belong to type: string, and the type is "integer"`},
		"a secret with a format":                {"types/Pass/code/format", "date-time", `field "code": it carries x-secret and format, a secret is a random text`},
		"a long form without a reason":          {"types/Pass/code/x-secret", "", `field "code": it carries only the type, write code: string`},
		"personal data that is false":           {"types/Note/title", "type: string\npersonalData: false", `field "title": personalData is false, the only value is true, remove the key when the field holds no personal data`},
		"personal data with a short name":       {"types/Note/title", "type: string\npersonal: true", `field "title": unknown key "personal", the keys are format, personalData, type, x-secret`},
		"personal data without a type":          {"types/Note/title", "personalData: true", `field "title": it has no type, add a line such as type: string`},
		"a store whose key is personal data":    {"types/Pass/id", "type: string\npersonalData: true", `store "PassStore": its key "id" is personal data, and each event in the table outbox holds the key as plain text, use a UUID as the key`},
		"a feed whose key is personal data":     {"types/Chat/reference", "type: string\npersonalData: true", `store "ChatStore": publishes: its key names "reference", which is personal data, and every error of the feed holds the key as plain text, use a UUID as the key`},
		"a format that generates nothing":       {"types/Chat/openedAt/format", "uuid", `field "openedAt": format "uuid" generates nothing, the only format is date-time`},
		"a date that sorts no store":            {"types/Note/title", "type: string\nformat: date-time", `type "Note": field "title": format date-time generates nothing here`},
		"a field that is a number":              {"types/Note/title", "7", `type "Note": field "title": it holds 7, a type is a name or a map with one of the keys list, map, optional`},
		"a type with a keyword as its file":     {"types/Match", "id: string", `type "Match": the file of the type gets the name match, which has a meaning in Rust`},
		"a store without the word Store":        {passes, "=> Passes", `store "Passes": the name of a store ends with Store`},
		"a store with the table of all changes": {passes, "=> OutboxStore", `store "OutboxStore": table name "outbox" is reserved, rename the store`},
		"a store with a name of SQLite":         {passes, "=> SqliteBadgeStore", `store "SqliteBadgeStore": table name "sqlite_badge" is reserved, rename the store`},
		"a store with an unknown row":           {passes + "/row", "Pas", `store "PassStore": its row Pas is not a type with fields`},
		"a store with an enum as its row":       {passes + "/row", "Mood", `store "PassStore": its row Mood is not a type with fields`},
		"a store with an unknown key field":     {passes + "/key", "number", `store "PassStore": its key names "number", the fields of Pass are code, id`},
		"a store without lookups":               {passes + "/lookups", "", `store "PassStore": it names no lookups, write an empty list`},
		"a store with an unknown adapter":       {passes + "/adapters/0", "disk", `store "PassStore": it names the adapter "disk", the adapters are memory, sqlite`},
		"a store that is true":                  {passes, "true", `store "PassStore": it holds true, it takes a map with the keys adapters, key, lookups, order, publishes, row, storage`},
		"a store with an unknown key":           {chats + "/order", "=> sort", `store "ChatStore": unknown key "sort", the keys are adapters, key, lookups, order, publishes, row, storage`},
		"a store without a domain":              {passes + "/storage", "", `store "PassStore": it names no storage, storage names the domain of the store, such as hotel`},
		"a domain that is no name":              {passes + "/storage", "My friends", `store "PassStore": storage "My friends": the name is not camel case`},
		"a domain with two spellings":           {passes + "/storage", "friendLIST", `stores: "friendLIST" and "friendList" both have the name friend_list in Rust`},
		"a domain whose stores differ":          {passes + "/adapters/1", "", `store "PassStore": it has the adapters memory, and the store ChatStore of the same domain friendList has memory, sqlite. One setting chooses the adapter of every store of a domain, so give them the same adapters`},
		"a store without a key":                 {passes + "/key", "", `store "PassStore": it names no key, key names the field that finds one row`},
		"a store without an adapter":            {chats + "/adapters", "[]", `store "ChatStore": it names no adapters, adapters is a list of memory, sqlite`},
		"a store with an adapter twice":         {chats + "/adapters/1", "sqlite", `store "ChatStore": it names the adapter "sqlite" twice`},
		"a store whose key is a secret":         {passes, "storage: friendList\nrow: Pass\nkey: code\nlookups: []\nadapters:\n  - memory", `store "PassStore": its key "code" is a secret, and every error of the store names the key`},
		"a store that sorts by a secret":        {passes, "storage: friendList\nrow: Pass\nkey: id\nlookups:\n  - by: []\n    answers: page\norder: code\nadapters:\n  - memory", `store "PassStore": its order "code" is a secret, and the order of digests means nothing`},
		"a lookup by a field that is no text":   {lookup + "/by/0", "topic", `store "ChatStore": lookup 0: its by names "topic", which is optional of string and has to be string or a type with enum`},
		"a lookup with a wrong answer":          {passes + "/lookups/0/answers", "all", `lookup 0: answers is one or page`},
		"a lookup that reads the key":           {passes + "/lookups/0/by/0", "id", `lookup 0: it reads "id", which is the key and always finds a row`},
		"a lookup with an unknown key":          {lookup + "/order", "openedAt", `lookup 0: unknown key "order", the keys are answers, by`},
		"a lookup by one text":                  {lookup + "/by", "reference", `lookup 0: by is a list of the fields that the lookup reads`},
		"a lookup without by":                   {lookup + "/by", "", `lookup 0: by is a list of the fields that the lookup reads`},
		"a lookup by null":                      {lookup + "/by", "null", `lookup 0: by is a list of the fields that the lookup reads`},
		"a lookup with null in its list":        {lookup + "/by/1", "null", `lookup 0: its by names "", the fields of Chat are`},
		"a lookup by an unknown field":          {lookup + "/by/0", "number", `lookup 0: its by names "number", the fields of Chat are`},
		"a lookup by one field twice":           {lookup + "/by/1", "reference", `lookup 0: it reads "reference" twice`},
		"one row of a lookup without a field":   {lookup, "by: []\nanswers: one", `lookup 0: it reads no field and answers one, a lookup without a field reads every row and answers page`},
		"two lookups without a field":           {chats + "/lookups", "- by: []\n  answers: page\n- by: []\n  answers: page", `lookup 1: another lookup already reads every row`},
		"two lookups by the same fields":        {chats + "/lookups", "- by:\n    - reference\n    - openedAt\n  answers: one\n- by:\n    - openedAt\n    - reference\n  answers: one", `lookup 1: another lookup already reads openedAt, reference`},
		"an order without a page":               {lookup + "/answers", "one", `store "ChatStore": it names an order, and no lookup answers a page`},
		"an order by an unknown field":          {chats + "/order", "created", `store "ChatStore": its order names "created", the fields of Chat are`},
		"an order by a field that is no text":   {chats + "/order", "topic", `store "ChatStore": its order names "topic", which is optional of string and has to be string`},
		"an order by the key":                   {chats + "/order", "id", `its order names "id", which is the key, and a store without an order already sorts by the key`},
		"an order by a field of the lookup":     {chats + "/order", "reference", `the lookup by reference sorts by "reference", and every row of its page holds the same value there`},
		"an order that is a list":               {chats + "/order", "- openedAt", `store "ChatStore": it names no order, order names the field that sorts a page`},
		"a secret that no lookup reads":         {passes + "/lookups/0", "by: []\nanswers: page", `store "PassStore": no lookup reads the secret "code"`},
		"a type with the name of the stored":    {"types/StoredPass", "id: string", `store "PassStore": the generator writes the type StoredPass`},
		"a row with a nested secret":            {"types/Chat/pass", "list: Pass", `store "ChatStore": the field "pass" holds the type Pass, which has a secret`},
		"a row with bytes":                      {"types/Chat/raw", "list: bytes", `store "ChatStore": the field "raw" holds bytes`},
		"an event with another field":           {"types/ChatEvent/size", "integer", `publishes: the event ChatEvent has the field "size", and the row Chat has none`},
		"an event with another type":            {"types/ChatEvent/topic", "string", `publishes: the field "topic" is string in the event ChatEvent and optional of string in the row Chat`},
		"an event with an unknown type":         {chats + "/publishes/event", "ChatEvents", `store "ChatStore": publishes: its event ChatEvents is not a type with fields`},
		"an event without a type":               {chats + "/publishes/event", "", `store "ChatStore": publishes: it names no event, event names the type that a subscriber receives`},
		"an event without a key":                {chats + "/publishes/key", "", `store "ChatStore": publishes: it names no key`},
		"an event with an unknown key":          {chats + "/publishes/key", "number", `store "ChatStore": publishes: its key names "number", the fields of Chat are`},
		"an event with a key that is no text":   {chats + "/publishes/key", "topic", `store "ChatStore": publishes: its key names "topic", which is optional of string and has to be string`},
		"an event without an adapter":           {chats + "/publishes/adapters", "", `store "ChatStore": publishes: it names no adapters, adapters is a list of memory`},
		"an event with an unknown adapter":      {chats + "/publishes/adapters/0", "sqlite", `store "ChatStore": publishes: it names the adapter "sqlite", the adapters are memory`},
		"a feed with an unknown key":            {chats + "/publishes/order", "id", `store "ChatStore": publishes: unknown key "order", the keys are adapters, event, key`},
		"an event with a secret as its key":     {passes + "/publishes", "event: ChatEvent\nkey: code\nadapters:\n  - memory", `store "PassStore": publishes: its key names "code", which is a secret`},
		"an event that holds a secret":          {passes + "/publishes", "event: Pass\nkey: id\nadapters:\n  - memory", `store "PassStore": publishes: the event Pass has the field "code", which is a secret of Pass`},
		"an event without the mark of its row":  {"types/Chat/topic", "type:\n  optional: string\npersonalData: true", `publishes: the event ChatEvent has the field "topic", which is personal data in the row Chat, add personalData: true to the field of the event`},
		"an event of two stores":                {passes + "/publishes", "event: ChatEvent\nkey: id\nadapters:\n  - memory", `store "PassStore": publishes: the store ChatStore already publishes ChatEvent, one event has one source`},
		"a store that nobody uses":              {"controllers/Friend/ports/2", "", `store "PassStore": no controller lists it below ports`},
		"an event that nobody uses":             {"controllers/Friend/ports/1", "", `store "ChatStore": it publishes ChatEvent and no controller lists the port ChatEventSubscribe`},
		"a store that is not declared":          {"controllers/Friend/ports/5", "RoomStore", `controller "Friend": port RoomStore is not declared, the stores are ChatStore, PassStore`},
		"a port listed twice":                   {"controllers/Friend/ports/1", "ChatStore", `controller "Friend": port 1: ChatStore is listed twice`},
		"a port with two declarations":          {"controllers/Note/ports/0", "name: Clock\nkind: readClock\nadapters:\n  - system\nspec:\n  a: b", `controller "Note": port 0: Clock is declared a second time with other settings`},
		"a port with an unknown kind":           {clock + "/kind", "readClok", `port "Clock" is of kind "readClok", the kinds are`},
		"a port with an unknown setting":        {"controllers/Note/ports/1/spec/directory", "nodeDir", `controller "Note": port 0: readFile names "nodeDir" as its directory, which is no parameter of the tool, the parameters are homeDir, noteDir`},
		"a port that ends like one of a store":  {clock + "/name", "ClockStore", `ClockStore ends like a port of a store, choose another name`},
		"a port that is not pascal case":        {"controllers/Friend/ports/0", "chatStore", `controller "Friend": port 0: "chatStore": the name starts with an upper case letter`},
		"a controller of the generator":         {"controllers/Note", "=> Changes", `controller "Changes": the name is reserved`},
		"a controller with the last word":       {"controllers/Note", "=> NoteController", `controller "NoteController": the generator adds the word Controller`},
		"a controller without a method":         {"controllers/Note/methods", "", `controller "Note": it has no methods, a controller has at least one method`},
		"a program without a controller":        {"controllers", "{}", "controllers is empty"},
		"a method that is not camel case":       {friend + "/openChat", "=> OpenChat", `controller "Friend": method "OpenChat": the name is not camel case`},
		"a method with a name of Rust":          {friend + "/openChat", "=> drop", `method "drop": the name is reserved`},
		"a method with an unknown input":        {friend + "/openChat/input", "OpenChatt", `controller "Friend": method "openChat": input OpenChatt is not a type, the types are AcceptRequest, Chat`},
		"a method that takes an enum":           {friend + "/openChat/input", "Mood", `method "openChat": input Mood is an enum`},
		"a method that answers a text":          {friend + "/openChat/answer", "string", `method "openChat": answer is string, a method answers a name below types, a list of one or boolean`},
		"a method that answers many booleans":   {friend + "/openChat/answer", "list: boolean", `method "openChat": answer is list of boolean, a method answers a name below types, a list of one or boolean`},
		"a method with an answer and a stream":  {friend + "/watch/answer", "Chat", `method "watch": it carries answer and stream`},
		"a method that changes and answers":     {"controllers/Note/methods/write/answer", "Note", `method "write": it changes something and answers`},
		"a method that changes without a port":  {friend + "/dropOldRequests", "changes: true", `method "dropOldRequests": it carries changes: true and no port of the controller changes something`},
		"a changing port without a method":      {"controllers/Note/methods/write/changes", "", `controller "Note": a port changes something and no method carries changes: true`},
		"a method that changes for a subject":   {"controllers/Note/methods/write/subject", "true", `method "write": it carries subject and changes`},
		"a method that changes and fails after": {"controllers/Note/methods/write/failAfter", "true", `method "write": it carries changes: true and failAfter: true, and the list of changes has the function for a failure already, so remove failAfter`},
		"a failure after an answer to a caller": {friend + "/accept/failAfter", "true", `method "accept": it carries subject and failAfter: true, only a command prints an answer together with a failure, and a command has no ticket`},
		"a failure after a stream":              {friend + "/watch/failAfter", "true", `method "watch": it carries stream and failAfter: true, only a command prints an answer together with a failure, and a command prints no stream`},
		"a method with false":                   {friend + "/accept/subject", "false", `method "accept": key "subject" is false`},
		"an error of the login":                 {"errors/chatIsUnknown", "=> unauthorized", `error "unauthorized": the name is reserved, unauthorized is the standard error with the status 401`},
		"an error with a name of a function":    {"errors/chatIsUnknown", "=> errorType", `error "errorType": the name is reserved, the generator writes the function error_type`},
		"an error with a name of Rust":          {"errors/chatIsUnknown", "=> self", `error "self": the name gives no function of Rust`},
		"an error that is not camel case":       {"errors/chatIsUnknown", "=> chat_is_unknown", `error "chat_is_unknown": the name is not camel case`},
		"an error as a text":                    {"errors/chatIsUnknown", "no chat", `error "chatIsUnknown": it holds a text, it takes a map with the keys httpStatus, message`},
		"an error with a kind":                  {"errors/chatIsUnknown/kind", "notFound", `error "chatIsUnknown": unknown key "kind", the keys are httpStatus, message`},
		"an error with the status of an answer": {"errors/chatIsUnknown/httpStatus", "200", `error "chatIsUnknown": httpStatus is 200, and the status of an error is a number from 400 to 599`},
		"an error with a status above 599":      {"errors/chatIsUnknown/httpStatus", "600", `error "chatIsUnknown": httpStatus is 600, and the status of an error is a number from 400 to 599`},
		"an error without a message":            {"errors/chatIsUnknown/message", "", `error "chatIsUnknown": it has no message, a person reads the message`},
		"a message with the separator":          {"errors/chatIsUnknown/message", `'no chat: has the reference "{reference}"'`, `error "chatIsUnknown": the message holds ": ", which separates the parts of an error chain`},
		"a message that is only a value":        {"errors/chatIsUnknown/message", "'{reference}'", `error "chatIsUnknown": the message "{reference}" holds no word of its own`},
		"a message with a value that is no arg": {"errors/chatIsUnknown/message", "no chat has the reference {self}", `error "chatIsUnknown": the value {self} gives no argument of a Rust function`},
		"a message with a brace around no name": {"errors/chatIsUnknown/message", "no chat has the reference {the reference}", `error "chatIsUnknown": the message holds a brace that surrounds no name`},
		"a message with a control character":    {"errors/chatIsUnknown/message", `"no chat\thas"`, `error "chatIsUnknown": the message holds a control character, and only a line break is allowed`},
		"a message with a line break at an end": {"errors/chatIsUnknown/message", `"no chat has\n"`, `error "chatIsUnknown": the message starts or ends with a line break, in YAML a text with more than one line starts with |-`},
		"two errors with one name in Rust":      {"errors/chatIsUNKNOWN", "httpStatus: 404\nmessage: gone", `already has the name chat_is_unknown in Rust`},
		"two errors with one text":              {"errors/aChatIsUnknown", "httpStatus: 404\nmessage: 'no chat has the reference \"{name}\"'", `can print the same text, so no case can tell them apart`},
		"two stores with one name in Rust":      {"stores/CHatStore", "storage: friendList\nrow: Note\nkey: title\nlookups: []\nadapters:\n  - memory", "stores: "},
		"a subject without a login":             {"login", "", `a method carries subject: true and login is missing`},
		"a login without a subject":             {friend + "/accept/subject", "", `login: no method carries subject: true`},
		"a login with an unknown adapter":       {"login/adapters/0", "open", `login: it names the adapter "open", the adapters are client, secret`},
		"a login without an adapter":            {"login/adapters", "", `login: it names no adapters, adapters is a list of client, secret`},
		"a login with an unknown setting":       {"login/spec/client", "=> secret", `login: its spec holds the setting "secret", the only setting is client`},
		"a login with a client that is absent":  {"login/spec", "", `login: declaring the client adapter of TicketVerifier: adapters names client and no client block is declared`},
		"a setting that is not camel case":      {"settings/noteDir", "=> note_dir", `setting "note_dir": the name is not camel case`},
		"a path that is a number":               {"settings/noteDir/type", "integer", `setting "noteDir": format directory needs type: string and no enum`},
		"a setting with a smallest number":      {"settings/noteDir", "type: number\nminimum: 1\ndefault: 2\ndescription: a", `setting "noteDir": unknown key "minimum"`},
		"a field with a smallest number":        {"types/OpenChat/memberAccountIds", "number:\n  minimum: 1", `field "memberAccountIds": unknown key "number", the keys are list, map, optional`},
		"a length without a secret":             {"settings/noteDir", "type: string\nminLength: 4\ndefault: a\ndescription: a", `setting "noteDir": minLength needs x-secret: true`},
		"a secret with a default":               {"settings/noteDir", "type: string\nx-secret: true\ndefault: a\ndescription: a", `setting "noteDir": it carries x-secret and a default, git holds no secret`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := controllers.Parse([]byte(yamltest.Change(t, program, test.at, test.to)))
			if err == nil || !strings.HasPrefix(err.Error(), "reading controllers.yaml: ") || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("the error is %v, want %s", err, test.want)
			}
		})
	}
}

func TestARowWithASecretTwoTypesDeepIsRefusedByName(t *testing.T) {
	changed := yamltest.Change(t, program, "types/Inner", "pass: Pass")
	changed = yamltest.Change(t, changed, "types/Chat/inner", "Inner")

	want := `store "ChatStore": the field "inner" holds the type Pass, which has a secret`
	if _, err := controllers.Parse([]byte(changed)); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("the error is %v, want %s", err, want)
	}
}

func TestAPortOfAServerThatBreaksItsKindIsRefusedByName(t *testing.T) {
	const (
		port      = "controllers/Friend/ports/4"
		setting   = "name: Place\nkind: readConfig\nadapters:\n  - setting\n"
		bySecret  = "name: Tokens\nkind: verifyToken\nadapters:\n  - secret\n"
		byKeySet  = "name: Tokens\nkind: verifyToken\nadapters:\n  - jwks\n"
		keySet    = "  jwks:\n    url: a\n    issuers:\n      - a\n"
		ofMail    = "spec:\n  subject: Mail\n"
		noKeySets = "    issuers: []\n"
	)

	extended := yamltest.Change(t, program, "types/Mail", "email: string")
	extended = yamltest.Change(t, extended, "types/Topic", "topic:\n  optional: string")
	extended = yamltest.Change(t, extended, "settings/tags", "type: array\nitems:\n  type: string\ndefault: []\ndescription: Tags of a note")

	for name, test := range map[string]struct{ at, to, want string }{
		"a clock without an instant":           {port + "/spec/instant", "", `readClock port "Clock" names no instant in its spec, instant is a type that holds one field, a required integer`},
		"a clock without a span":               {port + "/spec/span", "", `readClock port "Clock" names no span in its spec`},
		"a clock with an unknown type":         {port + "/spec/instant", "Moment", `readClock port "Clock" names instant "Moment", which is not a type below types`},
		"a clock with one type for both":       {port + "/spec/instant", "Span", `names "Span" as both its instant and its span, two settings name two types`},
		"a clock with an instant of two":       {port + "/spec/instant", "Note", `names instant "Note", which holds 2 fields`},
		"a clock with a span that is a text":   {port + "/spec/span", "AcceptRequest", `names span "AcceptRequest", whose field "id" is of type string`},
		"a clock without an adapter":           {port + "/adapters", "", `readClock port "Clock" names no adapters, adapters lists which of memory, system the engine emits`},
		"a clock with an empty list":           {port + "/adapters", "[]", `readClock port "Clock" names an empty adapters list`},
		"a clock with an unknown adapter":      {port + "/adapters/0", "ntp", `names adapter kind "ntp", a readClock adapter is one of memory, system`},
		"a clock with a setting of another":    {port + "/spec/value", "Note", `holds the setting value in its spec, the settings of readClock are instant, span`},
		"a clock with methods":                 {port + "/methods", "[]", `"methods"`},
		"settings without a kind":              {port, "name: Clock\nadapters:\n  - system", `port "Clock" names no kind and declares more than its name`},
		"a setting without a name":             {port, setting, `readConfig port "Place" names no setting in its spec, setting is the name of an entry below settings`},
		"a setting that nobody declares":       {port, setting + "spec:\n  setting: place", `readConfig port "Place" names setting "place", which is not an entry below settings, the entries are homeDir, noteDir, tags`},
		"a setting that is a directory":        {port, setting + "spec:\n  setting: noteDir", `names setting "noteDir", which is the path of a directory, a kind with a function such as readFile reads a path`},
		"a setting that is a list":             {port, setting + "spec:\n  setting: tags", `names setting "tags", which is of type array, a port answers a string, an integer or a boolean`},
		"the old value of a config port":       {port, setting + "spec:\n  value: Note", `readConfig port "Place" holds the setting value in its spec, the settings of readConfig are setting`},
		"a verifier without a subject":         {port, bySecret, `verifyToken port "Tokens" names no subject in its spec, subject is a type that holds at least one field, each a required string`},
		"a verifier with a number":             {port, bySecret + "spec:\n  subject: Span", `names subject "Span", whose field "millis" is of type integer`},
		"a verifier with an optional text":     {port, bySecret + "spec:\n  subject: Topic", `names subject "Topic", whose field "topic" is optional and of type string`},
		"a verifier without its key set":       {port, byKeySet + ofMail, `lists the jwks adapter and names no jwks issuers, issuers is a list of at least one string`},
		"a verifier without a url":             {port, byKeySet + ofMail + "  jwks:\n    issuers:\n      - a", `lists the jwks adapter and names no jwks url, url is a string`},
		"a verifier without an issuer":         {port, byKeySet + ofMail + "  jwks:\n    url: a\n" + noKeySets, `lists the jwks adapter and names no jwks issuers`},
		"a verifier with an unknown setting":   {port, byKeySet + ofMail + keySet + "    ttl: 3", `holds the setting ttl in its jwks block, the settings of the jwks adapter are issuers, url`},
		"a key set that no adapter reads":      {port, bySecret + ofMail + keySet, `declares a jwks block while its adapters do not list jwks`},
		"a subject without the email of a key": {port, byKeySet + "spec:\n  subject: Note\n" + keySet, `lists the jwks adapter and its subject "Note" holds no field email, which the adapter reads`},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := controllers.Parse([]byte(yamltest.Change(t, extended, test.at, test.to))); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("the error is %v, want %s", err, test.want)
			}
		})
	}
}
