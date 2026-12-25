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

package mailcontroller

import (
	"context"
	"encoding/json"
	"fmt"

	"example.org/desk/internal/types/desktypes"
	"example.org/desk/internal/types/runtypes"
)

const secondsForAnAnswer = 30

func (c *controller) Ask(ctx context.Context, ports Ports, input desktypes.Question) (desktypes.Answer, error) {
	question, err := json.Marshal(map[string]string{"title": input.Title})
	if err != nil {
		return desktypes.Answer{}, fmt.Errorf("writing the question: %w", err)
	}

	answer, err := ports.Reads.CallEngineToolInEngineDir(ctx, runtypes.CallEngineTool{
		Program: input.Engine, Arguments: []string{"--mcp"}, Tool: "show", Input: question, TimeLimit: secondsForAnAnswer,
	})
	if err != nil {
		return desktypes.Answer{}, fmt.Errorf("asking the engine: %w", err)
	}

	return desktypes.Answer{Text: string(answer)}, nil
}
