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

package vaultcontroller

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"example.org/vault/internal/types/runtypes"
	"example.org/vault/internal/types/vaulttypes"
)

func (c *controller) Changes(_ context.Context, _ Ports, input vaulttypes.Title, changes *runtypes.VaultChanges) error {
	changes.WriteFileInVaultDir(runtypes.WriteFile{Path: input.Title, Content: []byte("open"), Mode: 0o600})

	return nil
}

func (c *controller) Find(ctx context.Context, ports Ports, input vaulttypes.Search) (vaulttypes.Found, error) {
	password, err := ports.Safe.Password(ctx)
	if err != nil {
		return vaulttypes.Found{}, fmt.Errorf("reading the password: %w", err)
	}

	if input.Title == "crash" {
		panic("the vault crashed with the password " + password)
	}

	if strings.HasPrefix(input.Title, "closed") {
		return vaulttypes.Found{}, vaulttypes.NewVaultIsClosed(input.Title, password)
	}

	text, err := ports.Safe.Join(ctx, input.Title, "is", []string{password})
	if err != nil {
		return vaulttypes.Found{}, fmt.Errorf("joining the words: %w", err)
	}

	number, err := strconv.ParseInt(password, 10, 64)
	if err != nil {
		return vaulttypes.Found{}, fmt.Errorf("reading the password as a number: %w", err)
	}

	return vaulttypes.Found{
		ByPlace: map[string]string{password: "here"}, Greetings: input.Greetings, Labels: input.Labels, Number: number, Text: text,
	}, nil
}
