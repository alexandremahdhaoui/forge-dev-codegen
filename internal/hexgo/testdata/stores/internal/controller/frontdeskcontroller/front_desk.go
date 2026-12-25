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

package frontdeskcontroller

import (
	"context"
	"fmt"

	"example.org/stores/internal/types/storestypes"
)

func (c *controller) Book(ctx context.Context, ports Ports, input storestypes.Booking) (storestypes.Stay, error) {
	if err := ports.GuestStore.Put(ctx, storestypes.Guest{Id: input.GuestId, Name: input.GuestName}); err != nil {
		return storestypes.Stay{}, fmt.Errorf("keeping the guest: %w", err)
	}

	stay := storestypes.Stay{Id: input.StayId, GuestId: input.GuestId, Room: input.Room}
	if err := ports.StayStore.Put(ctx, stay); err != nil {
		return storestypes.Stay{}, fmt.Errorf("keeping the stay: %w", err)
	}

	stays, err := ports.StayStore.PageByRoom(ctx, input.Room, nil, nil)
	if err != nil {
		return storestypes.Stay{}, fmt.Errorf("reading the stays of the room: %w", err)
	}

	if len(stays) > 1 {
		return storestypes.Stay{}, storestypes.NewRoomIsTaken(input.Room)
	}

	return stay, nil
}
