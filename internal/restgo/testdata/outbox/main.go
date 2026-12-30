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

package main

import (
	"database/sql"
	"fmt"
	"os"

	_ "modernc.org/sqlite"
)

func printEvents(path string) error {
	database, err := sql.Open("sqlite", path)
	if err != nil {
		return fmt.Errorf("opening %q: %w", path, err)
	}

	rows, err := database.Query("SELECT json_remove(event, '$.time', '$.changedFields') FROM outbox ORDER BY position")
	if err != nil {
		return fmt.Errorf("reading the outbox: %w", err)
	}

	for rows.Next() {
		var event string
		if err := rows.Scan(&event); err != nil {
			return fmt.Errorf("reading an event: %w", err)
		}

		fmt.Println(event)
	}

	return rows.Err()
}

func main() {
	if err := printEvents(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
