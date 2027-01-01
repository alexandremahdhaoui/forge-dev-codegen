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

package exchangeadapter_test

import (
	"database/sql"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"example.org/stores/internal/adapter/passchangesubscribeadapter"
	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/types/storestypes"
)

var texts = []string{
	"",
	"plain",
	"quote \" backslash \\ slash / <b>&amp;</b>",
	"line\nreturn\rtab\tbell\u0007back\bfeed\fzero\x00delete\u007f",
	"ä 語 🎉 \u2028\u2029 \\u2028 \ufffd",
	"{\"json\":[1,null]} '; DROP TABLE pass; --",
}

var weights = []float64{
	0,
	math.Copysign(0, -1),
	0.1,
	-1.5,
	100,
	1e-5,
	0.00001234,
	1e-6,
	math.SmallestNonzeroFloat64,
	2.2250738585072014e-308,
	999999999999999,
	1e15,
	1e16,
	-1.2345678901234568e17,
	1e22,
	math.MaxFloat64,
}

type opened struct {
	passes   storeadapter.PassStore
	lines    storeadapter.ChatLineStore
	profiles storeadapter.ProfileStore
}

func must[T any](t *testing.T) func(value T, err error) T {
	t.Helper()

	return func(value T, err error) T {
		t.Helper()
		done(t, err)

		return value
	}
}

func done(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, path string) opened {
	t.Helper()

	feed := must[passchangesubscribeadapter.PassChangeSubscribe](t)(passchangesubscribeadapter.NewMemory(t.Context(), passchangesubscribeadapter.MemoryConfig{KeptEvents: "8MB"}))

	databases := storeadapter.NewSqliteDatabases()

	return opened{
		passes:   must[storeadapter.PassStore](t)(storeadapter.NewPassStoreSqlite(t.Context(), storeadapter.PassStoreSqliteConfig{Path: path}, databases, feed.Publish)),
		lines:    must[storeadapter.ChatLineStore](t)(storeadapter.NewChatLineStoreSqlite(t.Context(), storeadapter.ChatLineStoreSqliteConfig{Path: path}, databases)),
		profiles: must[storeadapter.ProfileStore](t)(storeadapter.NewProfileStoreSqlite(t.Context(), storeadapter.ProfileStoreSqliteConfig{Path: path}, databases)),
	}
}

func pass(id, secret string) storestypes.Pass {
	return storestypes.Pass{Id: id, AccountId: "account-1", Secret: secret, InviteCode: "invite of " + id, ExpiresAt: "2026-12-24T12:00:00.000Z"}
}

func line(id, text string, edits int64) storestypes.ChatLine {
	return storestypes.ChatLine{
		Id: id, ChatId: "chat-1", AccountId: "account-1", Line: text, PostedAt: "2026-10-30T12:00:01.000Z", Edits: edits, Mood: storestypes.MoodVeryLoud,
		Moods: map[string]storestypes.Mood{"ä": storestypes.MoodCalm, "": storestypes.MoodVeryLoud, "Z": storestypes.MoodCalm}, Weights: weights,
	}
}

func profile(account, tag string) storestypes.Profile {
	return storestypes.Profile{AccountId: account, Alias: "kay", Tag: tag}
}

func shownText(text *string) string {
	if text == nil {
		return "null"
	}

	return "text " + *text
}

func shownPass(row *storestypes.StoredPass) string {
	if row == nil {
		return "none"
	}

	note, label := "absent", "absent"
	if row.Note != nil {
		note = shownText(row.Note)
	}

	if row.Label != nil {
		label = shownText(*row.Label)
	}

	return fmt.Sprintf("%s|%s|%s|%t|%s|%s", row.Id, row.AccountId, row.ExpiresAt, row.Revoked, note, label)
}

func shownLines(rows []storestypes.ChatLine) string {
	text := ""
	for _, row := range rows {
		text += fmt.Sprintf("[%s|%s|%d]", row.Id, row.Line, row.Edits)
	}

	return text
}

func writeRows(t *testing.T, stores opened) {
	t.Helper()

	for at, text := range texts {
		done(t, stores.lines.Put(t.Context(), line(fmt.Sprintf("line-%d", at), text, math.MaxInt64-int64(at))))
	}

	done(t, stores.lines.Put(t.Context(), line("line-6", "smallest", math.MinInt64)))

	second := pass("pass-2", "second secret 語")
	second.Note, second.Label = &texts[3], new((*string)(nil))

	done(t, stores.passes.Put(t.Context(), pass("pass-1", "first secret")))
	done(t, stores.passes.Put(t.Context(), second))

	held := must[*storestypes.StoredPass](t)(stores.passes.GetBySecret(t.Context(), "first secret"))
	held.Revoked, held.Label = true, new(&texts[4])
	done(t, stores.passes.Update(t.Context(), *held))

	done(t, stores.profiles.Put(t.Context(), profile("account-1", "0001")))
	done(t, stores.profiles.Put(t.Context(), profile("account-2", "0002")))
	done(t, stores.profiles.Delete(t.Context(), "account-1"))
}

func goOn(t *testing.T, stores opened) string {
	t.Helper()

	answers := []string{}
	foundPass, foundLine, page := must[*storestypes.StoredPass](t), must[*storestypes.ChatLine](t), must[[]storestypes.ChatLine](t)

	for _, secret := range []string{"first secret", "second secret 語", "another"} {
		answers = append(answers, shownPass(foundPass(stores.passes.GetBySecret(t.Context(), secret))))
	}

	answers = append(answers, shownPass(foundPass(stores.passes.GetByAccountIdAndInviteCode(t.Context(), "account-1", "invite of pass-2"))))

	first := page(stores.lines.PageByChatId(t.Context(), "chat-1", nil, new(int64(4))))
	after := storeadapter.ChatLineCursorOf(first[len(first)-1])
	answers = append(answers, shownLines(first), shownLines(page(stores.lines.PageByChatId(t.Context(), "chat-1", &after, nil))))

	for _, text := range texts {
		id := "none"
		if row := foundLine(stores.lines.GetByLine(t.Context(), text)); row != nil {
			id = row.Id
		}

		answers = append(answers, id)
	}

	for _, err := range []error{
		stores.passes.Put(t.Context(), pass("pass-3", "first secret")),
		stores.profiles.Put(t.Context(), profile("account-3", "0002")),
		stores.profiles.Delete(t.Context(), "account-1"),
		stores.profiles.Delete(t.Context(), texts[4]),
	} {
		if err == nil {
			t.Fatal("a wrong step has no refusal")
		}

		answers = append(answers, err.Error())
	}

	held := foundPass(stores.passes.Get(t.Context(), "pass-2"))
	held.Note, held.Label = nil, nil
	done(t, stores.passes.Update(t.Context(), *held))
	done(t, stores.passes.Put(t.Context(), pass("pass-1", "new secret")))
	done(t, stores.passes.Delete(t.Context(), "pass-1"))
	done(t, stores.lines.Put(t.Context(), line("line-1", "changed", 0)))

	return strings.Join(append(answers, shownPass(foundPass(stores.passes.Get(t.Context(), "pass-2")))), "\n")
}

func TestBothLanguagesUseOneFile(t *testing.T) {
	stores := open(t, os.Getenv("EXCHANGED_FILE"))

	if answers := os.Getenv("ANSWERS_FILE"); answers != "" {
		done(t, os.WriteFile(answers, []byte(goOn(t, stores)), 0o600))

		return
	}

	writeRows(t, stores)
}

func waitForEveryWriter(t *testing.T, file, own, writers string) {
	t.Helper()
	done(t, os.WriteFile(file+"."+own, nil, 0o600))

	start := time.Now()

	for _, writer := range strings.Split(writers, ",") {
		for {
			if _, err := os.Stat(file + "." + writer); err == nil {
				break
			}

			if time.Since(start) > 2*time.Minute {
				t.Fatalf("the writers %s never started together", writers)
			}

			time.Sleep(time.Millisecond)
		}
	}
}

func TestAWriterAmongOtherWritersLosesNoWrite(t *testing.T) {
	const writes = 500

	file, own := os.Getenv("EXCHANGED_FILE"), os.Getenv("WRITER")
	profiles := open(t, file).profiles

	waitForEveryWriter(t, file, own, os.Getenv("WRITERS"))

	longest, lost := time.Duration(0), []error{}

	for number := range writes {
		start := time.Now()

		if err := profiles.Put(t.Context(), storestypes.Profile{AccountId: fmt.Sprintf("%s-%d", own, number), Alias: own, Tag: strconv.Itoa(number)}); err != nil {
			lost = append(lost, err)
		}

		longest = max(longest, time.Since(start))
	}

	fmt.Printf("the longest write of %s took %d ms\n", own, longest.Milliseconds())

	if len(lost) > 0 {
		t.Errorf("%s lost %d of %d writes, the first one with %v", own, len(lost), writes, lost[0])
	}
}

func TestARowThatRustCannotReadIsRefused(t *testing.T) {
	memory := must[storeadapter.ChatLineStore](t)(storeadapter.NewChatLineStoreMemory(t.Context(), storeadapter.ChatLineStoreMemoryConfig{Capacity: 9}, storeadapter.NewMemoryDatabase()))

	for name, lines := range map[string]storeadapter.ChatLineStore{"sqlite": open(t, os.Getenv("EXCHANGED_FILE")).lines, "memory": memory} {
		withoutAMood, wrongKey, wrongName := line("line-1", "text", 1), line("k\xff", "text", 1), line("line-2", "text", 1)
		wrongText := line("line-3", "a\u2028\xff", 1)
		withoutAMood.Mood = ""
		wrongName.Moods = map[string]storestypes.Mood{"\xff": storestypes.MoodCalm}

		for want, row := range map[string]storestypes.ChatLine{
			`putting chat_line "line-1": encoding chat_line "line-1": the field mood: it is "", and the values are ["calm" "very-loud"]`: withoutAMood,
			`encoding chat_line "k\xFF": invalid UTF-8 in a text`:                                                                        wrongKey,
			`encoding chat_line "line-2": invalid UTF-8 in a text`:                                                                       wrongName,
			`encoding chat_line "line-3": invalid UTF-8 in a text`:                                                                       wrongText,
		} {
			if err := lines.Put(t.Context(), row); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s\ngot  %v\nwant %s", name, err, want)
			}
		}

		if rows := must[[]storestypes.ChatLine](t)(lines.PageByChatId(t.Context(), "chat-1", nil, nil)); len(rows) != 0 {
			t.Errorf("%s keeps the refused rows %v", name, rows)
		}
	}
}

func TestEveryTableAsText(t *testing.T) {
	database := must[*sql.DB](t)(sql.Open("sqlite", os.Getenv("EXCHANGED_FILE")))

	defer func() { _ = database.Close() }()

	text := ""

	for _, query := range []string{
		"SELECT type || ' ' || name || ' ' || coalesce(sql, 'automatic') FROM sqlite_master ORDER BY type, name",
		"SELECT quote(id) || quote(body) FROM pass ORDER BY id",
		"SELECT quote(id) || quote(body) FROM chat_line ORDER BY id",
		`SELECT quote("accountId") || quote(body) FROM profile ORDER BY "accountId"`,
		"SELECT position || ' ' || json_remove(event, '$.time') FROM outbox ORDER BY position",
	} {
		rows := must[*sql.Rows](t)(database.Query(query))

		for rows.Next() {
			var row string

			done(t, rows.Scan(&row))
			text += row + "\n"
		}

		done(t, rows.Err())
	}

	done(t, os.WriteFile(os.Getenv("ANSWERS_FILE"), []byte(text), 0o600))
}
