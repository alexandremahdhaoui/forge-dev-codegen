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

package bellcontroller

import (
	"context"

	"example.org/inn/internal/types/bellclienttypes"
	"example.org/inn/internal/types/inntypes"
)

func (c *controller) Ring(ctx context.Context, ports Ports, input inntypes.Visit) error {
	_, err := ports.BellClient.RingBell(ctx, bellclienttypes.RingBellRequest{Guest: input.Guest})

	return err
}
