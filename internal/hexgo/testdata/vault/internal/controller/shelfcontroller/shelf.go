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

package shelfcontroller

import (
	"context"
	"fmt"

	"example.org/vault/internal/types/vaulttypes"
)

func (c *controller) Open(ctx context.Context, ports Ports, input vaulttypes.Title) (vaulttypes.Title, error) {
	if _, err := ports.Drawer.Code(ctx); err != nil {
		return vaulttypes.Title{}, fmt.Errorf("reading the code of the drawer: %w", err)
	}

	return input, nil
}
