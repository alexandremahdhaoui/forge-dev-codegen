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

package hexrust_test

import (
	"path/filepath"
	"strings"
	"testing"
)

const stores = "testdata/stores"

func storeFiles(t *testing.T, old, replacement string) (map[string]string, error) {
	t.Helper()

	root := copyOf(t, stores)
	if old != "" {
		change(t, root, specFile, old, replacement)
	}

	return generate(t, root, "driver/idle")
}

func mustHold(t *testing.T, files map[string]string, path string, texts ...string) {
	t.Helper()

	for _, text := range texts {
		if !strings.Contains(files[path], text) {
			t.Errorf("%s lacks %q\n%s", path, text, files[path])
		}
	}
}

func TestTheStoresKeepTheirContractInSqliteAndInMemory(t *testing.T) {
	root := copyOf(t, stores)
	generateInto(t, root, "driver/idle")

	out, err := cargo(t, root, "test")
	if err != nil {
		t.Fatalf("cargo test: %v\n%s", err, out)
	}

	for name, count := range map[string]string{"every_row": "7", "feed": "2", "keyed": "11", "order": "7", "private": "4", "secret": "10", "verifier": "26"} {
		_, rest, _ := strings.Cut(out, "Running tests/"+name+".rs")
		if summary, _, _ := strings.Cut(rest, "Running "); !strings.Contains(summary, "test result: ok. "+count+" passed") {
			t.Errorf("the contract %s did not run its %s tests\n%s", name, count, summary)
		}
	}

	if out, err := cargo(t, root, "clippy", "--all-targets", "--", "-D", "warnings"); err != nil {
		t.Fatalf("cargo clippy: %v\n%s", err, out)
	}
}

func TestAStoreWithAnOrderHasOneIndexForEachPageAndACursor(t *testing.T) {
	files, err := storeFiles(t, "", "")
	if err != nil {
		t.Fatal(err)
	}

	mustHold(t, files, "src/adapter/zz_generated_chat_line_sqlite.rs",
		`CREATE INDEX IF NOT EXISTS "chat_line_page_by_chat_id" ON "chat_line" (json_extract(body, '$.chatId'), json_extract(body, '$.postedAt'), "id");`,
		`CREATE INDEX IF NOT EXISTS "chat_line_page_by_account_id_and_chat_id" ON "chat_line" (json_extract(body, '$.accountId'), json_extract(body, '$.chatId'), json_extract(body, '$.postedAt'), "id");`,
	)
	mustHold(t, files, "src/port/zz_generated_fight_store.rs",
		"pub struct FightCursor {",
		"fn page_all(&self, after: Option<FightCursor>, limit: Option<i64>) -> Result<Vec<Fight>, FightStoreError>;",
		"#[error(\"paging every fight\")]",
		`Self::PageAll { .. } => "fight".to_string(),`,
	)
	mustHold(t, files, "src/adapter/zz_generated_fight_sqlite.rs", `self.rows_where("fight", &[], after.as_ref(), limit)`)

	if schema := files["src/adapter/zz_generated_fight_sqlite.rs"]; strings.Contains(schema, "CREATE INDEX") {
		t.Errorf("a page over every row needs no index of its own\n%s", schema)
	}
}

func TestAFailedSchemaNamesItsStoreAndEveryUniqueIndexAndNoCause(t *testing.T) {
	files, err := storeFiles(t, "    lookups: [{ by: [alias, tag], answers: one }]\n", "    lookups:\n      - by:\n          - alias\n        answers: one\n      - by:\n          - tag\n        answers: one\n      - by:\n          - alias\n          - tag\n        answers: one\n")
	if err != nil {
		t.Fatal(err)
	}

	for path, want := range map[string]string{
		"src/adapter/zz_generated_line_sqlite.rs":    `#[error("creating the schema of the line store in sqlite {path:?}")]`,
		"src/adapter/zz_generated_voucher_sqlite.rs": `#[error("creating the schema of the voucher store in sqlite {path:?}, holding the unique index voucher_unique_by_secret")]`,
		"src/adapter/zz_generated_badge_sqlite.rs":   `#[error("creating the schema of the badge store in sqlite {path:?}, holding the unique indexes badge_unique_by_secret and badge_unique_by_serial")]`,
		"src/adapter/zz_generated_profile_sqlite.rs": `#[error("creating the schema of the profile store in sqlite {path:?}, holding the unique indexes profile_unique_by_alias, profile_unique_by_tag and profile_unique_by_alias_and_tag")]`,
	} {
		mustHold(t, files, path, want)
	}
}

func TestAnOrderWithoutAFormatChecksNoInstant(t *testing.T) {
	files, err := storeFiles(t, "postedAt: { type: string, format: date-time }", "postedAt: string")
	if err != nil {
		t.Fatal(err)
	}

	mustHold(t, files, "src/port/zz_generated_chat_line_store.rs", "pub struct ChatLineCursor {")

	for _, path := range []string{"src/adapter/zz_generated_chat_line_sqlite.rs", "src/adapter/zz_generated_chat_line_memory.rs"} {
		if strings.Contains(files[path], "millisecond") || strings.Contains(files[path], "Stamp {") {
			t.Errorf("%s checks the form of an instant", path)
		}
	}
}

func TestAStoreWithoutAnOrderSortsByItsKeyAndHasNoCursor(t *testing.T) {
	files, err := storeFiles(t, "", "")
	if err != nil {
		t.Fatal(err)
	}

	mustHold(t, files, "src/port/zz_generated_member_store.rs",
		"fn page_all(&self, after: Option<String>, limit: Option<i64>) -> Result<Vec<Member>, MemberStoreError>;",
		"fn page_by_fight_id(&self, fight_id: &str, after: Option<String>, limit: Option<i64>) -> Result<Vec<Member>, MemberStoreError>;",
	)
	mustHold(t, files, "src/adapter/zz_generated_member_sqlite.rs", `ORDER BY \"id\" LIMIT ?{}`)

	for path, content := range files {
		if strings.Contains(content, "MemberCursor") {
			t.Errorf("%s holds a cursor of a store without an order", path)
		}
	}
}

func TestTheNameOfAStoreAndNotOfItsRowNamesItsTableItsFilesAndItsKeys(t *testing.T) {
	root := copyOf(t, stores)
	change(t, root, specFile, "  VoucherStore:\n    row: Voucher\n", "  ArchiveStore:\n    row: Voucher\n    key: id\n    lookups: [{ by: [secret], answers: one }]\n    adapters: [sqlite]\n  VoucherStore:\n    row: Voucher\n")
	change(t, root, specFile, "      - BadgeStore\n", "      - ArchiveStore\n      - BadgeStore\n")

	files := generateInto(t, root, "driver/idle")

	mustHold(t, files, "src/adapter/zz_generated_archive_sqlite.rs",
		`CREATE TABLE IF NOT EXISTS "archive"`,
		"use crate::types::voucher::{Voucher, StoredVoucher};",
		"fn put(&self, v: Voucher) -> Result<(), ArchiveStoreError> {",
	)
	mustHold(t, files, "src/adapter/zz_generated_voucher_sqlite.rs", `CREATE TABLE IF NOT EXISTS "voucher"`)

	if out, err := cargo(t, root, "check"); err != nil {
		t.Fatalf("cargo check: %v\n%s", err, out)
	}
}

func TestAStoredSecretNeedsTheCrateForItsDigest(t *testing.T) {
	root := copyOf(t, stores)
	change(t, root, "Cargo.toml", "aws-lc-rs = { version = \"1\", optional = true }\n", "")

	want := `store "BadgeStore": the digest of a stored secret needs the crates aws-lc-rs, and ` + filepath.Join(root, "Cargo.toml") + " names no aws-lc-rs under [dependencies]"
	if _, err := generate(t, root, "driver/idle"); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("the error is %v, want %s", err, want)
	}
}
