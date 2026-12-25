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
	"fmt"

	"example.org/stores/internal/types/storestypes"
)

func (c *controller) Rest(ctx context.Context) error {
	events, err := c.lineSubscribe.Subscribe(ctx, "chat-1")
	if err != nil {
		return fmt.Errorf("listening to the chat: %w", err)
	}

	line := storestypes.Line{ChatId: "chat-1", LineId: "line-1", Text: "hello"}
	if err := c.lineStore.Put(ctx, line); err != nil {
		return fmt.Errorf("keeping the line: %w", err)
	}

	if arrived := <-events; arrived != line {
		return fmt.Errorf("the feed brings %+v", arrived)
	}

	return nil
}
