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

package programtest

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const longestToolCall = time.Minute

func LogOfAToolThatCrashesAfterAnotherToolRan(t *testing.T, command *exec.Cmd, directory string, crashing, other *mcp.CallToolParams) string {
	t.Helper()

	var log strings.Builder

	command.Stderr = &log

	ctx, cancel := context.WithTimeout(t.Context(), longestToolCall)
	defer cancel()

	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, &mcp.CommandTransport{Command: command}, nil)
	if err != nil {
		t.Fatal(err)
	}

	crashed := make(chan struct{})

	go func() {
		defer close(crashed)

		_, _ = session.CallTool(ctx, crashing)
	}()

	for _, err := os.Stat(filepath.Join(directory, "started")); err != nil; _, err = os.Stat(filepath.Join(directory, "started")) {
		if ctx.Err() != nil {
			t.Fatalf("the tool %s never started", crashing.Name)
		}

		time.Sleep(10 * time.Millisecond)
	}

	if result, err := session.CallTool(ctx, other); err != nil || result.IsError {
		t.Errorf("the tool %s answers %+v and the error %v", other.Name, result, err)
	}

	Write(t, directory, "release", "")
	<-crashed

	_ = session.Close()

	return log.String()
}
