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

package safeadapter

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func plainJoin(_ context.Context, adapter *plain, first, second string, others []string) (string, error) {
	if directory, crashes := strings.CutPrefix(first, "crash after "); crashes {
		if err := waitForTheRelease(directory); err != nil {
			return "", err
		}

		panic("the vault crashed with the password " + adapter.password)
	}

	return strings.Join(append([]string{first, second}, others...), " "), nil
}

func waitForTheRelease(directory string) error {
	if err := os.WriteFile(filepath.Join(directory, "started"), nil, 0o600); err != nil {
		return fmt.Errorf("telling that the call has started: %w", err)
	}

	for {
		if _, err := os.Stat(filepath.Join(directory, "release")); err == nil {
			return nil
		}

		time.Sleep(10 * time.Millisecond)
	}
}
