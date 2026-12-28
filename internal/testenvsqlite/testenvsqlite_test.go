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

package testenvsqlite

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/storeddl"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yamltest"
)

const helloSpec = `
types:
  Greeting:
    id: string
    name: string
    count: integer
    note:
      optional: string
  PlayerScore:
    id: string
    score: integer
stores:
  GreetingStore:
    storage: greetings
    row: Greeting
    key: id
    lookups: []
    adapters:
      - sqlite
  PlayerScoreStore:
    storage: highScores
    row: PlayerScore
    key: id
    lookups: []
    adapters:
      - sqlite
  ReplyStore:
    storage: greetings
    row: Greeting
    key: id
    lookups: []
    adapters:
      - sqlite
  DraftStore:
    storage: drafts
    row: Greeting
    key: id
    lookups: []
    adapters:
      - memory
controllers:
  Greeting:
    ports:
      - GreetingStore
      - PlayerScoreStore
      - ReplyStore
      - DraftStore
    methods:
      find:
        answer: Greeting
`

const rowSpec = `types:
  Row: {}
stores:
  RowStore: {}
controllers:
  Row:
    ports:
      - RowStore
    methods:
      find:
        answer: Row
`

func storeSpec(t *testing.T, row, store string) []byte {
	t.Helper()

	return []byte(yamltest.Change(t, yamltest.Change(t, rowSpec, "types/Row", row), "stores/RowStore", "storage: rows\nrow: Row\n"+store))
}

func TestEveryStoreOfANamedDomainIsFoundWithTheNameOfItsTable(t *testing.T) {
	stores, err := Stores([]byte(helloSpec), []string{"greetings", "highScores"})
	if err != nil {
		t.Fatal(err)
	}

	found := []string{}
	for _, store := range stores {
		found = append(found, store.Domain+" "+store.Name+" "+store.Snake)
	}

	if want := "greetings GreetingStore greeting, greetings ReplyStore reply, highScores PlayerScoreStore player_score"; strings.Join(found, ", ") != want {
		t.Fatalf("got  %s\nwant %s", strings.Join(found, ", "), want)
	}

	if strings.Join(stores[0].Required, ",") != "id,name,count" && strings.Join(stores[0].Required, ",") != "count,id,name" {
		t.Errorf("GreetingStore required: %v", stores[0].Required)
	}
}

func TestADomainWithoutAFileIsRefusedByName(t *testing.T) {
	for names, want := range map[string]string{
		"GreetingStore":       `finding the domain "GreetingStore": no store of controllers.yaml has this storage`,
		"drafts":              `finding the domain "drafts": its stores have no adapter sqlite, so no program opens its file`,
		"greetings greetings": `finding the domain "greetings": it is listed twice`,
	} {
		if _, err := Stores([]byte(helloSpec), strings.Fields(names)); err == nil || err.Error() != want {
			t.Errorf("wanted the refusal %q, got %v", want, err)
		}
	}
}

func TestAFileThatIsNoControllerFileIsRefusedNamingTheFile(t *testing.T) {
	for _, doc := range []string{":\n  - :\n :", "paths: {}\n"} {
		if _, err := Stores([]byte(doc), []string{"greetings"}); err == nil || !strings.HasPrefix(err.Error(), "reading controllers.yaml: ") {
			t.Errorf("the document %q was not refused: %v", doc, err)
		}
	}
}

func TestALookupThatAnswersOneBecomesAUniqueIndexOverEveryFieldItReads(t *testing.T) {
	doc := storeSpec(t, "subject: string\nalias: string\ntag: string",
		"key: subject\nlookups:\n  - by:\n      - alias\n      - tag\n    answers: one\n  - by:\n      - alias\n    answers: page\nadapters:\n  - sqlite")

	stores, err := Stores(doc, []string{"rows"})
	if err != nil {
		t.Fatal(err)
	}

	want := `CREATE UNIQUE INDEX IF NOT EXISTS "row_unique_by_alias_and_tag" ON "row" (json_extract(body, '$.alias'), json_extract(body, '$.tag'));`

	got := storeddl.Table(storeddl.Shape{Snake: stores[0].Snake, Key: stores[0].Key, Uniques: stores[0].Uniques})
	if !strings.Contains(got, want) {
		t.Errorf("table:\n%s", got)
	}

	if strings.Contains(got, `row_unique_by_alias" ON`) {
		t.Errorf("a lookup that answers page must not become a unique index:\n%s", got)
	}
}

func TestACamelCaseKeyIsAQuotedColumnTheWriterSeeds(t *testing.T) {
	databases, err := Plan(storeSpec(t, "accountId: string", "key: accountId\nlookups: []\nadapters:\n  - sqlite"), []string{"rows"}, []byte(`{"cases":[{"case":"c","operation":"createRow","controllerReply":{"accountId":"a1"}}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(databases[0].Script, `"accountId" TEXT PRIMARY KEY`) || !strings.Contains(databases[0].Script, `INSERT INTO "row" ("accountId", body) VALUES ('a1',`) {
		t.Fatalf("the key is not a quoted column:\n%s", databases[0].Script)
	}

	writer, err := DetectWriter()
	if err != nil {
		t.Skip(err)
	}

	if err := writer.Write(context.Background(), filepath.Join(t.TempDir(), "row.db"), databases[0].Script); err != nil {
		t.Fatal(err)
	}
}

func TestTestenvSqliteSeedsTheSameTablesAndIndexesTheSqliteAdapterCreates(t *testing.T) {
	root := programtest.Copy(t, "../hexrust/testdata/stores")

	files, err := programtest.GenerateRoot(t, root)
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	doc := []byte(programtest.Read(t, root, "controllers.yaml"))
	indexes := 0

	const sharedByAllStores = "src/adapter/zz_generated_sqlite.rs"

	if _, exists := files[sharedByAllStores]; !exists {
		t.Fatalf("no file %s, so this test skips nothing", sharedByAllStores)
	}

	delete(files, sharedByAllStores)

	for path, content := range files {
		name, isStore := strings.CutSuffix(filepath.Base(path), "_sqlite.rs")
		if !isStore {
			continue
		}

		_, rest, found := strings.Cut(content, "const SCHEMA: &str = r#\"")
		if !found {
			t.Fatalf("%s holds no SCHEMA", path)
		}

		schema, _, _ := strings.Cut(rest, "\"#;")
		indexes += strings.Count(schema, "INDEX")
		store := storeOfTheFile(t, doc, strings.TrimPrefix(name, "zz_generated_"))

		if got := Script(store, nil); got != schema+"\n" {
			t.Errorf("testenv-sqlite seeds a schema the sqlite adapter does not create:\n got %q\nwant %q", got, schema+"\n")
		}
	}

	if indexes == 0 {
		t.Fatal("no adapter creates an index, so this proof compares nothing")
	}
}

func storeOfTheFile(t *testing.T, doc []byte, snake string) Store {
	t.Helper()

	name := ""
	for _, word := range strings.Split(snake, "_") {
		name += strings.ToUpper(word[:1]) + word[1:]
	}

	stores, err := Stores(doc, []string{"hotel", "records"})
	if err != nil {
		t.Fatal(err)
	}

	at := slices.IndexFunc(stores, func(s Store) bool { return s.Name == name+"Store" })
	if at == -1 {
		t.Fatalf("no domain has the store %sStore", name)
	}

	return stores[at]
}

func TestTheSqliteTableOfALookupByNoPropertyCarriesNoExtraIndex(t *testing.T) {
	doc := storeSpec(t, "id: string\nplace: string\nstartedAt:\n  type: string\n  format: date-time",
		"key: id\nlookups:\n  - by: []\n    answers: page\n  - by:\n      - place\n    answers: page\norder: startedAt\nadapters:\n  - sqlite")

	stores, err := Stores(doc, []string{"rows"})
	if err != nil {
		t.Fatal(err)
	}

	want := "CREATE TABLE IF NOT EXISTS \"row\" (\"id\" TEXT PRIMARY KEY, body TEXT NOT NULL);\n" +
		"CREATE INDEX IF NOT EXISTS \"row_page_by_place\" ON \"row\" (json_extract(body, '$.place'), json_extract(body, '$.startedAt'), \"id\");\n" +
		"CREATE TABLE IF NOT EXISTS audit (at TEXT NOT NULL, table_name TEXT NOT NULL, key TEXT NOT NULL, op TEXT NOT NULL, before TEXT, after TEXT);\n"

	if got := Script(stores[0], nil); got != want {
		t.Errorf("testenv-sqlite seeds:\n got %q\nwant %q", got, want)
	}
}

const helloVectors = `{
  "cases": [
    {
      "case": "create_valid_name",
      "operation": "createGreeting",
      "controllerReply": {"id": "6ba7b810-9dad-11d1-80b4-00c04fd430c8", "name": "Linus", "count": 0}
    },
    {
      "case": "create_empty_name_refused",
      "operation": "createGreeting",
      "expectedStatus": 422
    },
    {
      "case": "get_existing_id",
      "operation": "getGreeting",
      "controllerReply": {"id": "6ba7b810-9dad-11d1-80b4-00c04fd430c8", "name": "Linus", "count": 1}
    },
    {
      "case": "create_score",
      "operation": "createPlayerScore",
      "controllerReply": {"id": "s1", "score": 7}
    }
  ]
}`

func TestSeedsInsertsOnlyCreateVectorsThatCarryAControllerReply(t *testing.T) {
	stores, err := Stores([]byte(helloSpec), []string{"greetings", "highScores"})
	if err != nil {
		t.Fatal(err)
	}

	rows, err := Seeds([]byte(helloVectors), stores)
	if err != nil {
		t.Fatal(err)
	}

	if len(rows["greeting"]) != 1 {
		t.Fatalf("greeting rows: %+v", rows["greeting"])
	}

	if rows["greeting"][0].ID != "6ba7b810-9dad-11d1-80b4-00c04fd430c8" {
		t.Errorf("greeting id: %q", rows["greeting"][0].ID)
	}

	if rows["greeting"][0].Body != `{"id":"6ba7b810-9dad-11d1-80b4-00c04fd430c8","name":"Linus","count":0}` {
		t.Errorf("greeting body: %q", rows["greeting"][0].Body)
	}

	if len(rows["player_score"]) != 1 || rows["player_score"][0].ID != "s1" {
		t.Errorf("player_score rows: %+v", rows["player_score"])
	}
}

func TestSeedsFallsBackToTheStoreWhoseRequiredKeysTheReplyCovers(t *testing.T) {
	stores, err := Stores([]byte(helloSpec), []string{"highScores"})
	if err != nil {
		t.Fatal(err)
	}

	vectors := `{"cases":[{"case":"c","operation":"createThing","controllerReply":{"id":"x","score":1}}]}`

	rows, err := Seeds([]byte(vectors), stores)
	if err != nil {
		t.Fatal(err)
	}

	if len(rows["player_score"]) != 1 {
		t.Errorf("player_score rows: %+v", rows)
	}
}

func TestSeedsSkipsAnErrorCaseWhoseControllerReplyIsAbsentOrNull(t *testing.T) {
	stores, err := Stores([]byte(helloSpec), []string{"greetings"})
	if err != nil {
		t.Fatal(err)
	}

	vectors := `{"cases":[
	  {"case":"absent","operation":"createGreeting"},
	  {"case":"null","operation":"createGreeting","controllerReply":null}
	]}`

	rows, err := Seeds([]byte(vectors), stores)
	if err != nil {
		t.Fatal(err)
	}

	if len(rows) != 0 {
		t.Errorf("rows: %+v", rows)
	}
}

func TestPlanRefusesACreateCaseAnsweringARowOfNoDeclaredStoreNamingTheCaseTheOperationAndTheStores(t *testing.T) {
	for _, reply := range []string{`{"name":"no id"}`, `{"id":"x","other":true}`} {
		vectors := `{"cases":[{"case":"stray","operation":"createOther","controllerReply":` + reply + `}]}`

		_, err := Plan([]byte(helloSpec), []string{"greetings", "highScores"}, []byte(vectors))
		if err == nil {
			t.Fatalf("a create case answering %s matches no store and must be refused", reply)
		}

		for _, name := range []string{`"stray"`, "createOther", "GreetingStore, ReplyStore, PlayerScoreStore"} {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("the refusal names no %s: %v", name, err)
			}
		}
	}
}

func TestSeedsRefusesABrokenVectorsFileAndANonObjectReply(t *testing.T) {
	stores, _ := Stores([]byte(helloSpec), []string{"greetings"})

	if _, err := Seeds([]byte("{"), stores); err == nil {
		t.Error("a broken vectors file must be refused")
	}

	if _, err := Seeds([]byte(`{"cases":[{"operation":"createGreeting","controllerReply":[1]}]}`), stores); err == nil {
		t.Error("an array reply must be refused")
	}

	if _, err := Seeds([]byte(`{"cases":[{"operation":"createGreeting","controllerReply":{"id":1,"name":"n","count":0}}]}`), stores); err == nil {
		t.Error("a numeric id must be refused")
	}
}

func TestScriptQuotesEveryValueAndWritesOneAuditRowPerSeed(t *testing.T) {
	script := Script(Store{Snake: "greeting", Key: "id"}, []Row{{ID: "a'b", Body: `{"id":"a'b"}`}})

	if !strings.Contains(script, "INSERT INTO \"greeting\" (\"id\", body) VALUES ('a''b', '{\"id\":\"a''b\"}');") {
		t.Errorf("script:\n%s", script)
	}

	if !strings.Contains(script, "'greeting', 'a''b', 'seed', NULL,") {
		t.Errorf("script:\n%s", script)
	}
}

func TestTheScriptOfADomainCreatesTheTablesOfAllItsStoresWithTheirRows(t *testing.T) {
	databases, err := Plan([]byte(helloSpec), []string{"greetings", "highScores"}, []byte(helloVectors))
	if err != nil {
		t.Fatal(err)
	}

	if len(databases) != 2 || databases[0].Snake != "greetings" || databases[1].Snake != "high_scores" || databases[1].Upper != "HIGH_SCORES" {
		t.Fatalf("databases: %+v", databases)
	}

	greeting, reply := databases[0].Tables[0], databases[0].Tables[1]
	if len(greeting.Rows) != 1 || len(reply.Rows) != 0 || len(databases[1].Tables[0].Rows) != 1 {
		t.Fatalf("databases: %+v", databases)
	}

	if want := Script(greeting.Store, greeting.Rows) + Script(reply.Store, nil); databases[0].Script != want {
		t.Errorf("got  %s\nwant %s", databases[0].Script, want)
	}
}

func TestPlanWithoutVectorsYieldsEmptyTables(t *testing.T) {
	databases, err := Plan([]byte(helloSpec), []string{"highScores"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(databases[0].Tables[0].Rows) != 0 || databases[0].Script != storeddl.Table(storeddl.Shape{Snake: "player_score", Key: "id"})+"\n" {
		t.Errorf("databases: %+v", databases)
	}
}

func TestPlanReportsAMissingStoreAndABrokenVectorsFile(t *testing.T) {
	if _, err := Plan([]byte(helloSpec), []string{"Nope"}, nil); err == nil {
		t.Error("a missing store must be reported")
	}

	if _, err := Plan([]byte(helloSpec), []string{"greetings"}, []byte("{")); err == nil {
		t.Error("a broken vectors file must be reported")
	}
}

func TestTheDetectedWriterCreatesAFileThatHoldsTheSeededRows(t *testing.T) {
	writer, err := DetectWriter()
	if err != nil {
		t.Skip(err)
	}

	path := filepath.Join(t.TempDir(), "greeting.db")

	if err := writer.Write(context.Background(), path, Script(Store{Snake: "greeting", Key: "id"}, []Row{{ID: "1", Body: `{"id":"1"}`}})); err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if len(content) < 16 || string(content[:15]) != "SQLite format 3" {
		t.Errorf("header: %q", content[:min(len(content), 16)])
	}

	if !strings.Contains(string(content), `{"id":"1"}`) {
		t.Error("the seeded body must sit in the file")
	}
}

func TestASeedHoldingTwoRowsThatShareOneUniqueLookupIsRefusedByTheIndexThatNamesThem(t *testing.T) {
	writer, err := DetectWriter()
	if err != nil {
		t.Skip(err)
	}

	store := Store{Snake: "profile", Key: "subject", Uniques: [][]string{{"alias", "tag"}}}
	rows := []Row{
		{ID: "account-one", Body: `{"subject":"account-one","alias":"linus","tag":"blue"}`},
		{ID: "account-two", Body: `{"subject":"account-two","alias":"linus","tag":"blue"}`},
	}

	err = writer.Write(context.Background(), filepath.Join(t.TempDir(), "profile.db"), Script(store, rows))
	if err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed: index 'profile_unique_by_alias_and_tag'") {
		t.Fatalf("a duplicate seed was not refused by the unique index: %v", err)
	}
}

func TestASeedHoldingOneKeyTwiceIsRefusedRatherThanReplacingTheEarlierRow(t *testing.T) {
	writer, err := DetectWriter()
	if err != nil {
		t.Skip(err)
	}

	store := Store{Snake: "greeting", Key: "id"}
	rows := []Row{
		{ID: "one", Body: `{"id":"one","name":"first"}`},
		{ID: "one", Body: `{"id":"one","name":"second"}`},
	}

	err = writer.Write(context.Background(), filepath.Join(t.TempDir(), "greeting.db"), Script(store, rows))
	if err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed: greeting.id") {
		t.Fatalf("a repeated key was not refused: %v", err)
	}
}

func TestTheWriterReportsAScriptTheSqliteEngineRefuses(t *testing.T) {
	writer, err := DetectWriter()
	if err != nil {
		t.Skip(err)
	}

	path := filepath.Join(t.TempDir(), "broken.db")

	if err := writer.Write(context.Background(), path, "THIS IS NOT SQL;"); err == nil {
		t.Error("a broken script must be reported")
	}
}

func TestDetectWriterFailsWhenNeitherSqlite3NorPython3IsOnPath(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	if _, err := exec.LookPath("python3"); err == nil {
		t.Skip("python3 resolves without PATH")
	}

	if _, err := DetectWriter(); err == nil {
		t.Error("an empty PATH must leave no writer")
	}
}
