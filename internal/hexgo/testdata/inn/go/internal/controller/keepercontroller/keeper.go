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

package keepercontroller

import (
	"context"

	"example.org/inn/internal/types/inntypes"
	"example.org/inn/internal/types/runtypes"
)

func (c *controller) Open(ctx context.Context, ports Ports, input inntypes.Room) error {
	closed, err := ports.Reads.ReadFileInInnDir(ctx, runtypes.ReadFile{Path: input.Id})
	if err != nil {
		return err
	}

	if closed != nil {
		input.State = inntypes.RoomStateTaken
	}

	return ports.RoomStore.Put(ctx, input)
}
