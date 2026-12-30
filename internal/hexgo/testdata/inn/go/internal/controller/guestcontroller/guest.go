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

package guestcontroller

import (
	"context"

	"example.org/inn/internal/types/inntypes"
)

func (c *controller) Meet(ctx context.Context, ports Ports, input inntypes.Visit) (inntypes.Booking, error) {
	return inntypes.Booking{Guest: input.Guest, Room: ports.DoorName.Get(ctx)}, ports.Door.Meet(ctx, input.Party)
}

func (c *controller) Visit(ctx context.Context, ports Ports, input inntypes.Visit) (inntypes.Booking, error) {
	free, err := ports.RoomStore.PageByState(ctx, inntypes.RoomStateFree, nil, nil)
	if err != nil {
		return inntypes.Booking{}, err
	}

	if len(free) == 0 {
		return inntypes.Booking{}, inntypes.NewInnIsFull(input.Guest)
	}

	if err := ports.Door.Pause(ctx); err != nil {
		return inntypes.Booking{}, err
	}

	room := inntypes.Room{Id: free[0].Id, Guest: input.Guest, State: inntypes.RoomStateTaken}
	if err := ports.RoomStore.Put(ctx, room); err != nil {
		return inntypes.Booking{}, err
	}

	if input.Guest == "crash" {
		panic("the guest falls down the stairs")
	}

	return inntypes.Booking{Guest: input.Guest, Room: room.Id}, nil
}
