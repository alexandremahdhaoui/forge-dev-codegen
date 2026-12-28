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

package contractadapter_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"example.org/stores/internal/adapter/passchangesubscribeadapter"
	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/types/storestypes"
)

const (
	secret       = "5f0c6c1e-6f0d-4c57-9a55-0a8f9f1c2d3e"
	secretDigest = "sha256:5a37ae15b1daa8dee37008a52a984b5b1e7cf100aae71209afaf8e7d7f10da50"
	invite       = "b7a1d1c2-3f5e-4d6a-8b9c-1d2e3f4a5b6c"
	inviteDigest = "sha256:9cc9ffab7375df20738d90f7b9b83649235d4e050db11d7c77dd406a2ba30b9c"
	expiresAt    = "2026-12-24T12:00:00.000Z"
)

func pass(id, plain string) storestypes.Pass {
	return storestypes.Pass{
		Id: id, AccountId: "account-1", Secret: plain, InviteCode: invite + strings.TrimPrefix(id, "pass-1"), ExpiresAt: expiresAt,
	}
}

func newChanges(t *testing.T) passchangesubscribeadapter.PassChangeSubscribe {
	t.Helper()

	return must[passchangesubscribeadapter.PassChangeSubscribe](t)(passchangesubscribeadapter.NewMemory(t.Context(), passchangesubscribeadapter.MemoryConfig{}))
}

func passesAt(t *testing.T, path string, feed passchangesubscribeadapter.PassChangeSubscribe) storeadapter.PassStore {
	t.Helper()

	return must[storeadapter.PassStore](t)(storeadapter.NewPassStoreSqlite(t.Context(), storeadapter.PassStoreSqliteConfig{Path: path}, storeadapter.NewSqliteDatabases(), feed.Publish))
}

func inBothPassStores(t *testing.T, play func(t *testing.T, store storeadapter.PassStore, feed passchangesubscribeadapter.PassChangeSubscribe)) {
	t.Helper()

	t.Run("sqlite", func(t *testing.T) {
		feed := newChanges(t)
		play(t, passesAt(t, freePath(t), feed), feed)
	})
	t.Run("memory", func(t *testing.T) {
		feed := newChanges(t)
		config := storeadapter.PassStoreMemoryConfig{Capacity: 8}
		play(t, must[storeadapter.PassStore](t)(storeadapter.NewPassStoreMemory(t.Context(), config, storeadapter.NewMemoryDatabase(), feed.Publish)), feed)
	})
}

func saysNoSecret(t *testing.T, said any) {
	t.Helper()

	text := fmt.Sprintf("%v %+v %#v", said, said, said)
	if err, isError := said.(error); isError {
		text += err.Error()
	}

	for _, hidden := range []string{secret, secretDigest, invite, inviteDigest} {
		if strings.Contains(text, hidden) {
			t.Errorf("a secret stands in %s", text)
		}
	}
}

func isMissing(err error) bool {
	var failed *storeadapter.PassStoreError

	return errors.As(err, &failed) && failed.Failure == storeadapter.PassStoreMissing
}

func TestThePlainTextStandsNowhereInTheSqliteFileNorInItsWriteAheadLog(t *testing.T) {
	path := freePath(t)
	other := otherProgram(t, path)
	run(t, other, "PRAGMA journal_mode = WAL")
	run(t, other, "SELECT count(*) FROM sqlite_schema")

	store := passesAt(t, path, newChanges(t))
	found := must[*storestypes.StoredPass](t)

	done(t, store.Put(t.Context(), pass("pass-1", secret)))
	done(t, store.Put(t.Context(), pass("pass-1", secret)))

	held := *found(store.GetBySecret(t.Context(), secret))
	held.Revoked = true

	done(t, store.Update(t.Context(), held))
	same(t, found(store.GetByAccountIdAndInviteCode(t.Context(), "account-1", invite)), &held)

	if store.Put(t.Context(), pass("pass-2", secret)) == nil {
		t.Error("two passes have one secret")
	}

	done(t, store.Delete(t.Context(), "pass-1"))

	log := must[[]byte](t)(os.ReadFile(path + "-wal"))
	written := string(must[[]byte](t)(os.ReadFile(path))) + string(log)

	if len(log) == 0 || !strings.Contains(written, secretDigest) || !strings.Contains(written, inviteDigest) {
		t.Error("the files miss a digest")
	}

	if strings.Contains(written, secret) || strings.Contains(written, invite) {
		t.Error("the files hold a plain text")
	}
}

func TestAPassIsFoundByItsPlainTextAndNeverByItsDigest(t *testing.T) {
	inBothPassStores(t, func(t *testing.T, store storeadapter.PassStore, _ passchangesubscribeadapter.PassChangeSubscribe) {
		done(t, store.Put(t.Context(), pass("pass-1", secret)))

		found, page := must[*storestypes.StoredPass](t), must[[]storestypes.StoredPass](t)
		held := storestypes.StoredPassOf(pass("pass-1", secret))

		same(t, found(store.GetBySecret(t.Context(), secret)), &held)
		same(t, found(store.Get(t.Context(), "pass-1")), &held)
		same(t, found(store.GetByAccountIdAndInviteCode(t.Context(), "account-1", invite)), &held)
		same(t, page(store.PageByAccountId(t.Context(), "account-1", nil, nil)), []storestypes.StoredPass{held})
		same(t, len(page(store.PageByAccountId(t.Context(), "account-1", new(storeadapter.PassCursorOf(held)), nil))), 0)

		for _, wrong := range []string{secretDigest, strings.TrimPrefix(secretDigest, "sha256:"), "", invite} {
			same(t, found(store.GetBySecret(t.Context(), wrong)), (*storestypes.StoredPass)(nil))
		}
	})
}

func TestAnUpdateChangesEveryOtherPropertyAndTheSecretStillOpensThePass(t *testing.T) {
	inBothPassStores(t, func(t *testing.T, store storeadapter.PassStore, feed passchangesubscribeadapter.PassChangeSubscribe) {
		done(t, store.Put(t.Context(), pass("pass-1", secret)))

		changes := must[<-chan storestypes.PassChange](t)(feed.Subscribe(t.Context(), "account-1"))
		found := must[*storestypes.StoredPass](t)

		revoked := *found(store.GetBySecret(t.Context(), secret))
		revoked.Revoked, revoked.Note = true, new("rotated")
		done(t, store.Update(t.Context(), revoked))

		same(t, found(store.GetBySecret(t.Context(), secret)), &revoked)
		same(t, found(store.GetByAccountIdAndInviteCode(t.Context(), "account-1", invite)), &revoked)

		select {
		case change := <-changes:
			same(t, change, storestypes.PassChange{AccountId: "account-1", Revoked: true})
		case <-time.After(10 * time.Second):
			t.Error("no change arrives")
		}

		revoked.Id = "pass-9"
		if err := store.Update(t.Context(), revoked); !isMissing(err) {
			t.Errorf("got %v", err)
		}

		same(t, found(store.Get(t.Context(), "pass-9")), (*storestypes.StoredPass)(nil))
	})
}

func TestNullAndAbsentAndAValueStayApartAfterAPutAndAfterAnUpdate(t *testing.T) {
	inBothPassStores(t, func(t *testing.T, store storeadapter.PassStore, _ passchangesubscribeadapter.PassChangeSubscribe) {
		labels := []**string{nil, new((*string)(nil)), new(new("gold"))}
		found := must[*storestypes.StoredPass](t)

		for _, put := range labels {
			labelled := pass("pass-1", secret)
			labelled.Label = put
			done(t, store.Put(t.Context(), labelled))

			held := *found(store.GetBySecret(t.Context(), secret))
			same(t, held.Label, put)

			for _, updated := range labels {
				held.Label = updated
				done(t, store.Update(t.Context(), held))
				same(t, found(store.Get(t.Context(), "pass-1")).Label, updated)
			}
		}
	})
}

func TestAnOldRowThatNobodyFindsStillBlocksItsSerialForAnotherKeyAndNotForItsOwn(t *testing.T) {
	path := freePath(t)
	store := must[storeadapter.BadgeStore](t)(storeadapter.NewBadgeStoreSqlite(t.Context(), storeadapter.BadgeStoreSqliteConfig{Path: path}, storeadapter.NewSqliteDatabases()))
	run(t, otherProgram(t, path), "INSERT INTO badge (id, body) VALUES ('old', ?1)", `{"id":"old","secret":"`+invite+`","serial":"serial-1"}`)

	found := must[*storestypes.StoredBadge](t)
	same(t, found(store.GetBySerial(t.Context(), "serial-1")), (*storestypes.StoredBadge)(nil))
	refused(t, store.Put(t.Context(), storestypes.Badge{Id: "new", Secret: secret, Serial: "serial-1"}),
		`the badge store already holds "serial-1" for the lookup by serial, and that lookup answers one`)

	done(t, store.Put(t.Context(), storestypes.Badge{Id: "old", Secret: secret, Serial: "serial-1"}))
	same(t, found(store.GetBySerial(t.Context(), "serial-1")).Id, "old")
}

func TestASecondPassWithTheSameSecretIsRefusedAndTheRefusalNamesNoSecret(t *testing.T) {
	inBothPassStores(t, func(t *testing.T, store storeadapter.PassStore, _ passchangesubscribeadapter.PassChangeSubscribe) {
		done(t, store.Put(t.Context(), pass("pass-1", secret)))

		bySecret := store.Put(t.Context(), pass("pass-2", secret))
		refused(t, bySecret, `the pass store already holds "hidden" for the lookup by secret, and that lookup answers one`)
		saysNoSecret(t, bySecret)

		sameInvite := pass("pass-3", "another")
		sameInvite.InviteCode = invite
		byInvite := store.Put(t.Context(), sameInvite)
		refused(t, byInvite, `the pass store already holds "account-1, hidden" for the lookup by accountId, inviteCode, and that lookup answers one`)
		saysNoSecret(t, byInvite)
	})
}

func TestAStoreWhoseOnlyLookupIsTheSecretFindsAndRefusesLikeEveryOtherStore(t *testing.T) {
	opened, found := must[storeadapter.VoucherStore](t), must[*storestypes.StoredVoucher](t)

	for _, store := range []storeadapter.VoucherStore{
		vouchersAt(t, freePath(t)),
		opened(storeadapter.NewVoucherStoreMemory(t.Context(), storeadapter.VoucherStoreMemoryConfig{Capacity: 8}, storeadapter.NewMemoryDatabase())),
	} {
		done(t, store.Put(t.Context(), storestypes.Voucher{Id: "voucher-1", Secret: secret}))
		done(t, store.Update(t.Context(), storestypes.StoredVoucher{Id: "voucher-1"}))

		same(t, found(store.GetBySecret(t.Context(), secret)), &storestypes.StoredVoucher{Id: "voucher-1"})
		same(t, found(store.GetBySecret(t.Context(), secretDigest)), (*storestypes.StoredVoucher)(nil))

		err := store.Put(t.Context(), storestypes.Voucher{Id: "voucher-2", Secret: secret})
		if err == nil {
			t.Error("two vouchers have one secret")
		}

		saysNoSecret(t, err)
	}
}

func TestAFailingStatementNamesNeitherThePlainTextNorTheDigest(t *testing.T) {
	path := freePath(t)
	store := passesAt(t, path, newChanges(t))
	done(t, store.Put(t.Context(), pass("pass-1", secret)))
	held := *must[*storestypes.StoredPass](t)(store.Get(t.Context(), "pass-1"))
	run(t, otherProgram(t, path), "DROP TABLE pass")

	_, bySecret := store.GetBySecret(t.Context(), secret)
	_, byInvite := store.GetByAccountIdAndInviteCode(t.Context(), "account-1", invite)

	for _, err := range []error{
		bySecret, byInvite, store.Put(t.Context(), pass("pass-1", secret)), store.Update(t.Context(), held), store.Delete(t.Context(), "pass-1"),
	} {
		if err == nil {
			t.Error("a store without its table answers")
		}

		saysNoSecret(t, err)
	}
}

func TestThePrintedPassHidesEverySecretAndNamesEveryProperty(t *testing.T) {
	shown := fmt.Sprintf("%+v", pass("pass-1", secret))
	saysNoSecret(t, shown)
	saysNoSecret(t, pass("pass-1", secret))

	for _, property := range []string{"Secret:hidden", "InviteCode:hidden", "Id:pass-1", "Revoked:false"} {
		if !strings.Contains(shown, property) {
			t.Errorf("%s misses %s", shown, property)
		}
	}
}

func TestARowThatAnOlderProgramWroteWithItsPlainTextIsNeverFound(t *testing.T) {
	path := freePath(t)
	store := passesAt(t, path, newChanges(t))
	other := otherProgram(t, path)
	found, page := must[*storestypes.StoredPass](t), must[[]storestypes.StoredPass](t)

	for id, body := range map[string]map[string]any{
		"half":   {"secret": "another-uuid", "inviteCode": inviteDigest},
		"plain":  {"secret": secret, "inviteCode": invite},
		"hex":    {"secret": strings.TrimPrefix(secretDigest, "sha256:"), "inviteCode": inviteDigest},
		"upper":  {"secret": strings.ReplaceAll(secretDigest, "a", "A"), "inviteCode": inviteDigest},
		"short":  {"secret": secretDigest[:70], "inviteCode": inviteDigest},
		"other":  {"secret": strings.ReplaceAll(secretDigest, "sha256:", "sha512:"), "inviteCode": inviteDigest},
		"number": {"secret": 7, "inviteCode": inviteDigest},
		"none":   {"inviteCode": inviteDigest},
	} {
		body["id"], body["accountId"], body["expiresAt"], body["revoked"] = id, id, expiresAt, false
		run(t, other, "INSERT INTO pass (id, body) VALUES (?1, ?2)", id, string(must[[]byte](t)(json.Marshal(body))))

		same(t, found(store.Get(t.Context(), id)), (*storestypes.StoredPass)(nil))
		same(t, found(store.GetByAccountIdAndInviteCode(t.Context(), id, invite)), (*storestypes.StoredPass)(nil))
		same(t, len(page(store.PageByAccountId(t.Context(), id, nil, nil))), 0)

		if err := store.Delete(t.Context(), id); !isMissing(err) {
			t.Errorf("deleting %s gives %v", id, err)
		}

		if err := store.Update(t.Context(), storestypes.StoredPassOf(pass(id, secret))); !isMissing(err) {
			t.Errorf("changing %s gives %v", id, err)
		}
	}

	same(t, found(store.GetBySecret(t.Context(), secret)), (*storestypes.StoredPass)(nil))
	same(t, found(store.GetBySecret(t.Context(), secretDigest)), (*storestypes.StoredPass)(nil))

	done(t, store.Put(t.Context(), pass("plain", secret)))
	same(t, found(store.GetBySecret(t.Context(), secret)).Id, "plain")
}
