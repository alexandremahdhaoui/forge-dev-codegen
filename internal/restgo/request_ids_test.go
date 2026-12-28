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

package restgo_test

const requestIDsTest = `package requestids

import (
	"context"
	"math/rand/v2"
	"regexp"
	"testing"
)

var (
	formOfAnID    = regexp.MustCompile("^[0-9a-f]{16}$")
	formOfATrace  = regexp.MustCompile("^[0-9a-f]{32}$")
	traceOfClient = "4bf92f3577b34da6a3ce929d0e0e4736"
)

func TestARequestKeepsTheTraceOfTheClientAndGetsItsOwnIDs(t *testing.T) {
	sent := "00-" + traceOfClient + "-00f067aa0ba902b7-00"
	ids, other := After(sent, rand.Uint64), After(sent, rand.Uint64)

	if ids.TraceID != traceOfClient || ids.ParentSpanID != "00f067aa0ba902b7" || ids.TraceFlags != "00" {
		t.Errorf("the request has the ids %+v", ids)
	}

	if !formOfAnID.MatchString(ids.RequestID) || !formOfAnID.MatchString(ids.SpanID) || ids.RequestID == ids.SpanID || ids.RequestID == other.RequestID {
		t.Errorf("two requests have the ids %+v and %+v", ids, other)
	}

	if got, want := ids.TraceParent(), "00-"+traceOfClient+"-"+ids.SpanID+"-00"; got != want {
		t.Errorf("a client sends the header %q, want %q", got, want)
	}

	if seen, isKnown := Of(With(context.Background(), ids)); !isKnown || seen != ids {
		t.Errorf("the context holds %+v, want %+v", seen, ids)
	}
}

func TestAHeaderWithAMistakeStartsANewTrace(t *testing.T) {
	for _, sent := range []string{
		"", "a-b-c-d",
		"00-00000000000000000000000000000000-00f067aa0ba902b7-01",
		"00-" + traceOfClient + "-0000000000000000-01",
		"00-4BF92F3577B34DA6A3CE929D0E0E4736-00f067aa0ba902b7-01",
		"01-" + traceOfClient + "-00f067aa0ba902b7-01",
		"00-" + traceOfClient + "-00f067aa0ba902b7-01-x",
	} {
		ids := After(sent, rand.Uint64)
		if !formOfATrace.MatchString(ids.TraceID) || ids.TraceID == traceOfClient || ids.ParentSpanID != "" || ids.TraceFlags != "01" {
			t.Errorf("the header %q gives the ids %+v", sent, ids)
		}
	}
}
`
