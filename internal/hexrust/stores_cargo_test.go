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
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const stores = "testdata/stores"

func storeFiles(t *testing.T, at, to string) (map[string]string, error) {
	t.Helper()

	root := copyOf(t, stores)
	if at != "" {
		programtest.Set(t, root, specFile, at, to)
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

func randomNumbers(t *testing.T, root string) []float64 {
	t.Helper()

	random := rand.New(rand.NewPCG(2026, 12))
	numbers := make([]float64, 0, 10_000)
	lines := &strings.Builder{}

	for len(numbers) < cap(numbers) {
		number := random.Float64() * 1000
		if len(numbers)%2 == 1 {
			number = math.Float64frombits(random.Uint64())
		}

		if math.IsNaN(number) || math.IsInf(number, 0) {
			continue
		}

		text, err := json.Marshal(number)
		if err != nil {
			t.Fatal(err)
		}

		numbers = append(numbers, number)
		fmt.Fprintf(lines, "%d %s\n", math.Float64bits(number), text)
	}

	programtest.Write(t, root, "numbers_of_go.txt", lines.String())

	return numbers
}

func goReadsTheSameNumbers(t *testing.T, root string, numbers []float64) {
	t.Helper()

	lines := strings.Split(strings.TrimSpace(programtest.Read(t, root, "numbers_of_rust.txt")), "\n")
	if len(lines) != len(numbers) {
		t.Fatalf("Rust wrote %d numbers of %d", len(lines), len(numbers))
	}

	for index, line := range lines {
		sample := struct{ Value float64 }{}
		if err := json.Unmarshal([]byte(line), &sample); err != nil {
			t.Fatalf("reading %s: %v", line, err)
		}

		if math.Float64bits(sample.Value) != math.Float64bits(numbers[index]) {
			t.Errorf("Go reads %v from %s, want %v", sample.Value, line, numbers[index])
		}
	}
}

func copyOfTheStoresWithAServer(t *testing.T) string {
	t.Helper()

	root := copyOf(t, stores)
	programtest.CopyOver(t, root, "testdata/stores_server")
	programtest.Change(t, root, specFile, programtest.ErrorOfTheStores, programtest.ErrorOfTheStores+programtest.StatusOfTheError)

	return root
}

func TestOnlyADomainThatAServerUsesHasATableForEvents(t *testing.T) {
	t.Parallel()

	root := copyOf(t, stores)
	for file, content := range programtest.Build(t, root) {
		if strings.Contains(content, "outbox") {
			t.Errorf("a program without a server writes events in %s", file)
		}
	}

	if out, err := cargo(t, root, "clippy", "--", "-D", "warnings"); err != nil {
		t.Errorf("cargo clippy: %v\n%s", err, out)
	}

	storesWithEvents := func(root string) []string {
		names := []string{}

		for file, content := range programtest.Build(t, root) {
			if strings.HasSuffix(file, ".rs") && strings.Contains(content, "INSERT INTO outbox") {
				names = append(names, strings.TrimPrefix(file, "src/adapter/zz_generated_"))
			}
		}

		return slices.Sorted(slices.Values(names))
	}

	records := []string{"badge_sqlite.rs", "order_sqlite.rs", "sample_sqlite.rs"}
	root = copyOfTheStoresWithAServer(t)

	if files := storesWithEvents(root); !slices.Contains(files, records[1]) || !slices.Contains(files, "stay_sqlite.rs") {
		t.Errorf("a program whose server uses both domains writes events only in %v", files)
	}

	programtest.RemoveTheBookingFromTheServer(t, root, "src/driver/rest/forge-dev.yaml")
	programtest.Change(t, root, wiringFile, "  StaySubscribe:\n    keptEvents: 8MB\n", "")

	if files := storesWithEvents(root); !slices.Equal(files, records) {
		t.Errorf("a server of the domain records writes events in %v, want %v", files, records)
	}

	if out, err := cargo(t, root, "clippy", "--", "-D", "warnings"); err != nil {
		t.Errorf("cargo clippy of a server of the domain records: %v\n%s", err, out)
	}
}

func TestTheStoresKeepTheirContractInSqliteAndInMemory(t *testing.T) {
	t.Parallel()

	root := copyOfTheStoresWithAServer(t)
	programtest.Build(t, root)
	programtest.Change(t, root, "src/adapter/zz_generated_google_verifier_jwks.rs", "PAUSE_BETWEEN_FETCHES: Duration = Duration::from_secs(60)", "PAUSE_BETWEEN_FETCHES: Duration = Duration::from_secs(5)")
	numbers := randomNumbers(t, root)

	out, err := cargo(t, root, "test")
	if err != nil {
		t.Fatalf("cargo test: %v\n%s", err, out)
	}

	goReadsTheSameNumbers(t, root, numbers)

	for name, count := range map[string]string{"allowed_values": "3", "deleted_text": "3", "every_row": "7", "feed": "7", "keyed": "13", "missing_tables": "9", "numbers": "1", "order": "7", "outbox": "12", "power_cut": "1", "personal_data": "7", "private": "5", "secret": "10", "transaction": "19", "verifier": "26", "write_lock": "3"} {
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
	mustHold(t, files, "src/adapter/zz_generated_fight_sqlite.rs", `Self::rows_where(connection, "fight", &[], after.as_ref(), limit)`)

	if schema := files["src/adapter/zz_generated_fight_sqlite.rs"]; strings.Contains(schema, "CREATE INDEX") {
		t.Errorf("a page over every row needs no index of its own\n%s", schema)
	}
}

func TestAFailedSchemaNamesItsStoreAndEveryUniqueIndexAndNoCause(t *testing.T) {
	files, err := storeFiles(t, "stores ProfileStore lookups", "- by:\n    - alias\n  answers: one\n- by:\n    - tag\n  answers: one\n- by:\n    - alias\n    - tag\n  answers: one")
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
	files, err := storeFiles(t, "types ChatLine postedAt", "string")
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
	programtest.Change(t, root, specFile, "      - VoucherStore\n", "      - ArchiveStore\n      - VoucherStore\n")
	programtest.Set(t, root, specFile, "stores ArchiveStore", "storage: hotel\nrow: Voucher\nkey: id\nlookups:\n  - by:\n      - secret\n    answers: one\nadapters:\n  - memory\n  - sqlite")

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
