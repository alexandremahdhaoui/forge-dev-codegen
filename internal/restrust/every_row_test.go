package restrust_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const fightStoreSpec = `
openapi: 3.1.0
info:
  title: Combat stores
  version: 1.0.0
paths: {}
components:
  schemas:
    Fight:
      type: object
      x-store:
        key: id
        lookups:
          - { by: [], answers: page }
        adapters: [sqlite, memory]
      required: [id, place, startedAt]
      properties:
        id:
          type: string
        place:
          type: string
        startedAt:
          type: string
          format: date-time
`

const fightStoreBlock = `      x-store:
        key: id
        lookups:
          - { by: [], answers: page }
        adapters: [sqlite, memory]
`

func withFightStore(t *testing.T, block string) string {
	t.Helper()

	spec := strings.Replace(fightStoreSpec, fightStoreBlock, block, 1)
	if spec == fightStoreSpec {
		t.Fatal("the fight fixture no longer holds its x-store block, so this proof changes nothing")
	}

	return spec
}

func storeOnlyFiles(t *testing.T, spec string) map[string]string {
	t.Helper()

	files, err := restrust.Generate([]byte(spec), restrust.Options{Service: "songe-combat"})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	byPath := map[string]string{}
	for _, f := range files {
		byPath[f.Path] = f.Content
	}

	return byPath
}

func TestALookupByNoPropertyGeneratesPageAllOverEveryRowInKeyOrder(t *testing.T) {
	byPath := storeOnlyFiles(t, fightStoreSpec)

	wantIn(t, byPath, "port/zz_generated_fight_store.rs",
		"fn page_all(&self, after: Option<String>, limit: Option<i64>) -> Result<Vec<Fight>, FightStoreError>;",
	)
	wantIn(t, byPath, "adapter/zz_generated_fight_sqlite.rs",
		"fn page_all(&self, after: Option<String>, limit: Option<i64>) -> Result<Vec<Fight>, FightStoreError> {",
		`self.rows_where("fight", &[], after.as_deref(), limit)`,
		"let filter = if clauses.is_empty() {",
		`"SELECT body FROM \"fight\"{filter} ORDER BY \"id\" LIMIT ?{}"`,
		`clauses.push(format!("\"id\" > ?{}", bound.len() + 1));`,
	)
	wantIn(t, byPath, "adapter/zz_generated_fight_memory.rs",
		"fn page_all(&self, after: Option<String>, limit: Option<i64>) -> Result<Vec<Fight>, FightStoreError> {",
		"self.rows_where(&[], after.as_deref(), limit)",
		".filter(|(key, _)| after.is_none_or(|cursor| key.as_str() > cursor))",
	)

	for path, content := range byPath {
		if strings.Contains(content, "page_by_") {
			t.Errorf("%s names a page_by_ method, while a lookup by no property is page_all:\n%s", path, content)
		}
	}
}

func TestALookupByNoPropertyWithAnOrderPagesEveryRowInOrderThenKey(t *testing.T) {
	byPath := storeOnlyFiles(t, withFightStore(t, "      x-store:\n        key: id\n        lookups:\n          - { by: [], answers: page }\n        order: startedAt\n        adapters: [sqlite, memory]\n"))

	wantIn(t, byPath, "port/zz_generated_fight_store.rs",
		"pub struct FightCursor {",
		"fn page_all(&self, after: Option<FightCursor>, limit: Option<i64>) -> Result<Vec<Fight>, FightStoreError>;",
	)
	wantIn(t, byPath, "adapter/zz_generated_fight_sqlite.rs",
		`self.rows_where("fight", &[], after.as_ref(), limit)`,
		`"SELECT body FROM \"fight\"{filter} ORDER BY json_extract(body, '$.startedAt'), \"id\" LIMIT ?{}"`,
		`clauses.push(format!("(json_extract(body, '$.startedAt'), \"id\") > (?{}, ?{})", bound.len() + 1, bound.len() + 2));`,
	)
	wantIn(t, byPath, "adapter/zz_generated_fight_memory.rs",
		"self.rows_where(&[], after.as_ref(), limit)",
		".cmp(&right.started_at)",
		".then_with(|| left.id.cmp(&right.id))",
	)
}

func TestALookupByNoPropertyAnsweringOneIsRefusedByName(t *testing.T) {
	parseRefusal(t,
		withFightStore(t, "      x-store:\n        key: id\n        lookups:\n          - { by: [], answers: one }\n        adapters: [sqlite, memory]\n"),
		`reading schema "Fight": x-store declares a lookup by no property answering one, a lookup by no property reads every row and answers page`,
	)
}

func TestTwoLookupsByNoPropertyOnOneStoreAreRefusedByName(t *testing.T) {
	parseRefusal(t,
		withFightStore(t, "      x-store:\n        key: id\n        lookups:\n          - { by: [], answers: page }\n          - { by: [], answers: page }\n        adapters: [sqlite, memory]\n"),
		`reading schema "Fight": x-store declares a lookup by no property twice`,
	)
}

func TestAnUnknownAnswerWordOnALookupByNoPropertyNamesNoPropertyInItsRefusal(t *testing.T) {
	parseRefusal(t,
		withFightStore(t, "      x-store:\n        key: id\n        lookups:\n          - { by: [], answers: all }\n        adapters: [sqlite, memory]\n"),
		`reading schema "Fight": the lookup by no property answers "all", a lookup answers one of one, page`,
	)
}

func TestAStoreWithALookupByNoPropertyGetsAPageAllArmThatReadsPagingEveryRowOfTheStore(t *testing.T) {
	byPath := storeOnlyFiles(t, fightStoreSpec)

	wantIn(t, byPath, "port/zz_generated_fight_store.rs",
		"    #[error(\"paging every fight\")]\n    PageAll {\n        #[source]\n        source: Box<dyn std::error::Error + Send + Sync>,\n    },",
	)

	for _, path := range []string{"adapter/zz_generated_fight_sqlite.rs", "adapter/zz_generated_fight_memory.rs"} {
		wantIn(t, byPath, path, ".map_err(|source| FightStoreError::PageAll {")

		if strings.Contains(byPath[path], "FightStoreError::Lookup {") {
			t.Errorf("%s answers a page of every row with the Lookup arm, which names a property:\n%s", path, byPath[path])
		}
	}

	greeting, err := generatedByPath(t, helloSpec)
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	if strings.Contains(greeting["port/zz_generated_greeting_store.rs"], "PageAll") {
		t.Errorf("a store with no lookup by no property holds a PageAll arm:\n%s", greeting["port/zz_generated_greeting_store.rs"])
	}
}

func TestThePageAllArmAnswersTheStoreSnakeAsItsSubject(t *testing.T) {
	byPath := storeOnlyFiles(t, fightStoreSpec)

	wantIn(t, byPath, "port/zz_generated_fight_store.rs",
		`            Self::PageAll { .. } => "fight".to_string(),`,
	)
}

func TestTheGeneratedSqliteAdapterTakesTheIdOfEveryReadFromItsCallerAndAReadByNoPropertyNamesTheStore(t *testing.T) {
	fight := storeOnlyFiles(t, fightStoreSpec)

	greeting, err := generatedByPath(t, helloSpec)
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	wantIn(t, fight, "adapter/zz_generated_fight_sqlite.rs",
		"fn rows_where(&self, id: &str, pairs: &[(FightColumn, &str)],",
		"FightSqliteError::Sql {\n            id: id.to_string(),",
		"FightSqliteError::Json {\n                id: id.to_string(),",
		`self.rows_where("fight", &[], after.as_deref(), limit)`,
	)
	wantIn(t, greeting, "adapter/zz_generated_greeting_sqlite.rs",
		`self.rows_where(&[name].join(", "), &[(GreetingColumn::Name, name)], after.as_deref(), limit)`,
	)

	for path, content := range map[string]string{
		"adapter/zz_generated_fight_sqlite.rs":    fight["adapter/zz_generated_fight_sqlite.rs"],
		"adapter/zz_generated_greeting_sqlite.rs": greeting["adapter/zz_generated_greeting_sqlite.rs"],
	} {
		if strings.Contains(content, "pairs.is_empty()") {
			t.Errorf("%s decides at run time which word names its read:\n%s", path, content)
		}
	}
}

func TestTheSqliteTableOfALookupByNoPropertyCarriesNoExtraIndex(t *testing.T) {
	byPath := storeOnlyFiles(t, withFightStore(t, "      x-store:\n        key: id\n        lookups:\n          - { by: [], answers: page }\n          - { by: [place], answers: page }\n        order: startedAt\n        adapters: [sqlite]\n"))

	wantIn(t, byPath, "adapter/zz_generated_fight_sqlite.rs",
		"const SCHEMA: &str = r#\"CREATE TABLE IF NOT EXISTS \"fight\" (\"id\" TEXT PRIMARY KEY, body TEXT NOT NULL);\n"+
			"CREATE INDEX IF NOT EXISTS \"fight_page_by_place\" ON \"fight\" (json_extract(body, '$.place'), json_extract(body, '$.startedAt'), \"id\");\n"+
			"CREATE TABLE IF NOT EXISTS audit (",
	)
}

func TestADocumentWithNoPathsAndAnXStoreSchemaGeneratesAStoreOnlyCell(t *testing.T) {
	byPath := storeOnlyFiles(t, fightStoreSpec)

	for _, path := range []string{
		"types/zz_generated_fight.rs",
		"port/zz_generated_fight_store.rs",
		"adapter/zz_generated_fight_sqlite.rs",
		"adapter/zz_generated_fight_memory.rs",
		cellmanifest.FileName,
	} {
		if _, ok := byPath[path]; !ok {
			t.Errorf("the store only cell writes no %s", path)
		}
	}

	m, err := cellmanifest.Parse([]byte(byPath[cellmanifest.FileName]))
	if err != nil {
		t.Fatalf("parsing the manifest: %v", err)
	}

	if len(m.Provides.Ports) != 1 || m.Provides.Ports[0].Trait != "FightStore" {
		t.Errorf("the store only cell provides ports %+v, want the one FightStore", m.Provides.Ports)
	}

	if len(m.Provides.Adapters) != 2 {
		t.Errorf("the store only cell provides adapters %+v, want the sqlite and the memory FightStore", m.Provides.Adapters)
	}
}

func TestADocumentWithNoPathsAndNoXStoreSchemaIsRefusedByName(t *testing.T) {
	parseRefusal(t,
		withFightStore(t, ""),
		"reading the OpenAPI paths: there are none and no schema declares x-store, a service's surface is its paths or its stores",
	)
}

func TestAStoreOnlyCellOnBothSidesWritesAndMountsNoClientWire(t *testing.T) {
	byPath, err := generatedByPath(t, fightStoreSpec)
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	if _, ok := byPath["port/zz_generated_fight_store.rs"]; !ok {
		t.Fatal("the store only cell on both sides writes no fight store port, so this proof generated nothing")
	}

	if _, ok := byPath["adapter/zz_generated_wire.rs"]; ok {
		t.Error("the store only cell writes adapter/zz_generated_wire.rs, while it has no client to serve")
	}

	if strings.Contains(byPath["adapter/mod.rs"], "zz_generated_wire") {
		t.Errorf("the store only cell mounts the client wire:\n%s", byPath["adapter/mod.rs"])
	}
}

func TestAStoreOnlyCellWritesNoDriverFileAndItsManifestListsNoDriver(t *testing.T) {
	byPath := storeOnlyFiles(t, fightStoreSpec)

	for path := range byPath {
		if strings.HasPrefix(path, "driver/") && path != "driver/mod.rs" {
			t.Errorf("the store only cell writes the driver file %s", path)
		}
	}

	if strings.Contains(byPath["driver/mod.rs"], "mod ") {
		t.Errorf("the store only cell mounts a driver module:\n%s", byPath["driver/mod.rs"])
	}

	m, err := cellmanifest.Parse([]byte(byPath[cellmanifest.FileName]))
	if err != nil {
		t.Fatalf("parsing the manifest: %v", err)
	}

	if len(m.Provides.Drivers) != 0 || len(m.Provides.Controllers) != 0 {
		t.Errorf("the store only cell provides drivers %+v and controllers %+v", m.Provides.Drivers, m.Provides.Controllers)
	}
}
