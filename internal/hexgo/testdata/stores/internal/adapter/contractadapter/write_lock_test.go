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
	"testing"
	"time"

	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/types/storestypes"
)

func vouchersAt(t *testing.T, path string) storeadapter.VoucherStore {
	t.Helper()

	return must[storeadapter.VoucherStore](t)(storeadapter.NewVoucherStoreSqlite(t.Context(), storeadapter.VoucherStoreSqliteConfig{Path: path}, storeadapter.NewSqliteDatabases()))
}

func whileAnotherConnectionWrites(t *testing.T, path string, write func() error) {
	t.Helper()

	other := otherProgram(t, path)
	run(t, other, "BEGIN IMMEDIATE")
	run(t, other, "INSERT INTO audit VALUES ('now', 'other', 'other', 'put', NULL, NULL)")

	saved := make(chan error, 1)

	go func() {
		time.Sleep(300 * time.Millisecond)

		_, err := other.Exec("COMMIT")
		saved <- err
	}()

	err := write()

	done(t, <-saved)
	done(t, err)
}

func TestAPutAndADeleteWaitUntilAnotherConnectionHasSavedItsWrite(t *testing.T) {
	path := freePath(t)
	store := profilesAt(t, path)

	whileAnotherConnectionWrites(t, path, func() error { return store.Put(t.Context(), kayOne) })
	same(t, must[*storestypes.Profile](t)(store.Get(t.Context(), "account-1")), &kayOne)

	whileAnotherConnectionWrites(t, path, func() error { return store.Delete(t.Context(), "account-1") })
	same(t, must[*storestypes.Profile](t)(store.Get(t.Context(), "account-1")), (*storestypes.Profile)(nil))
}

func TestAPutAndAnUpdateOfARowWithASecretWaitForAnotherConnection(t *testing.T) {
	path := freePath(t)
	store := vouchersAt(t, path)
	held := storestypes.StoredVoucher{Id: "voucher-1"}

	whileAnotherConnectionWrites(t, path, func() error {
		return store.Put(t.Context(), storestypes.Voucher{Id: "voucher-1", Secret: secret})
	})
	whileAnotherConnectionWrites(t, path, func() error { return store.Update(t.Context(), held) })
	same(t, must[*storestypes.StoredVoucher](t)(store.GetBySecret(t.Context(), secret)), &held)
}
