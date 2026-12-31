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

package storeddl

import (
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	outboxTableName = "outbox"
	OutboxTable     = "CREATE TABLE IF NOT EXISTS " + outboxTableName + " (position INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE, event TEXT NOT NULL, confirmedAt TEXT);\n" +
		"CREATE INDEX IF NOT EXISTS outbox_confirmed_at ON " + outboxTableName + " (confirmedAt);"

	NextEvents = "SELECT position, id, iif(json_valid(event), json(event), json_quote(event))," +
		" iif(json_valid(event), CAST(round(coalesce(unixepoch(event ->> 'time', 'subsec'), 0) * 1000) AS INTEGER), 0)" +
		" FROM " + outboxTableName + " WHERE confirmedAt IS NULL AND position > ?1 ORDER BY position LIMIT ?2"
	ConfirmEvents = "UPDATE " + outboxTableName + " SET confirmedAt = " + timeInUTC + " WHERE position IN (SELECT value FROM json_each(?1))"
	WaitingEvents = "SELECT count(*), coalesce((SELECT iif(json_valid(event), event ->> 'time', NULL) FROM " + outboxTableName +
		" WHERE confirmedAt IS NULL ORDER BY position LIMIT 1), 'an unknown time'), EXISTS (SELECT 1 " + expired + ") FROM " + outboxTableName + " WHERE confirmedAt IS NULL"
	DeleteExpiredEvents = "DELETE FROM " + outboxTableName + " WHERE position IN (SELECT position " + expired + " LIMIT 1024)"

	expired = "FROM " + outboxTableName + " WHERE confirmedAt < strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '-24 hours')"

	randomUUID = "lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89AB', 1 + (random() & 3), 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6)))"
	timeInUTC  = "strftime('%Y-%m-%dT%H:%M:%fZ', 'now')"
)

func EventOfPut(object string) string {
	return event(object, "iif(?4 IS NULL, 'created', 'updated')", "?5")
}

func EventOfDelete(object string) string { return event(object, "'deleted'", "NULL") }

func event(object, change, after string) string {
	const (
		before = "?4"
		origin = "json_object('action', nullif(?2, ''), 'userId', nullif(?3, ''))"
	)

	fields := func(row string) string {
		return "SELECT key, value FROM json_each(" + row + ") WHERE value IS NOT NULL"
	}
	onlyIn := func(row, other string) string {
		return "SELECT key FROM (" + fields(row) + " EXCEPT " + fields(other) + ")"
	}

	return "INSERT INTO " + outboxTableName + " (id, event) SELECT " + randomUUID +
		", json_patch(json_object('time', " + timeInUTC + ", 'object', " + Literal(object) + ", 'objectId', ?1, 'change', " + change + ", 'changedFields', json(names)), " + origin + ")" +
		" FROM (SELECT json_group_array(key) AS names FROM (" + onlyIn(before, after) + " UNION " + onlyIn(after, before) + " ORDER BY key))" +
		" WHERE names <> '[]'"
}

func Joint(properties []string) string {
	snakes := make([]string, 0, len(properties))

	for _, property := range properties {
		snakes = append(snakes, rustname.Snake(property))
	}

	return strings.Join(snakes, "_and_")
}

func Identifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func Literal(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func Index(snake string, properties []string) string {
	return snake + "_unique_by_" + Joint(properties)
}

func PageIndex(snake string, properties []string) string {
	return snake + "_page_by_" + Joint(properties)
}

func Extract(property string) string {
	return "json_extract(body, " + Literal("$."+property) + ")"
}

func OrderBy(order, key string) string {
	if order == "" {
		return Identifier(key)
	}

	return Extract(order) + ", " + Identifier(key)
}

type Shape struct {
	Snake   string
	Key     string
	Order   string
	Uniques [][]string
	Pages   [][]string
}

func Table(shape Shape) string {
	statements := []string{"CREATE TABLE IF NOT EXISTS " + Identifier(shape.Snake) + " (" + Identifier(shape.Key) + " TEXT PRIMARY KEY, body TEXT NOT NULL);"}

	for _, properties := range shape.Uniques {
		statements = append(statements, "CREATE UNIQUE INDEX IF NOT EXISTS "+Identifier(Index(shape.Snake, properties))+" ON "+Identifier(shape.Snake)+" ("+extracts(properties)+");")
	}

	for _, properties := range shape.Pages {
		if len(properties) == 0 {
			continue
		}

		statements = append(statements, "CREATE INDEX IF NOT EXISTS "+Identifier(PageIndex(shape.Snake, properties))+" ON "+Identifier(shape.Snake)+" ("+extracts(properties)+", "+OrderBy(shape.Order, shape.Key)+");")
	}

	return strings.Join(statements, "\n")
}

func extracts(properties []string) string {
	read := make([]string, 0, len(properties))

	for _, property := range properties {
		read = append(read, Extract(property))
	}

	return strings.Join(read, ", ")
}
