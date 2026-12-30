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

package dooradapter

import (
	"context"
	"errors"
	"time"
)

func systemMeet(_ context.Context, adapter *system, party int64) error {
	deadline := time.Now().Add(2 * time.Second)

	for adapter.present.Add(1); adapter.present.Load() < party; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			adapter.present.Add(-1)

			return errors.New("the guests did not meet")
		}
	}

	return nil
}
