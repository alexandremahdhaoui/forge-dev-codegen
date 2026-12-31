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

package storeadapter

import (
	"reflect"
	"testing"
)

type nested struct {
	Names  []string
	Values map[string][]byte
	Next   *nested
}

func nestedValues() map[string][]nested {
	last := nested{Names: []string{}, Values: map[string][]byte{}}
	first := nested{Names: []string{"a"}, Values: map[string][]byte{"key": []byte("text")}, Next: &last}

	return map[string][]nested{"held": {first}, "none": nil}
}

func TestACopySharesNoValueWithItsOriginAtAnyDepth(t *testing.T) {
	origin := nestedValues()

	own := ownCopyOf(origin)
	if !reflect.DeepEqual(own, nestedValues()) {
		t.Errorf("the copy is %+v, want %+v", own, nestedValues())
	}

	inner := own["held"][0]
	inner.Names[0] = "changed"
	inner.Values["key"][0] = 'x'
	inner.Values["another"] = nil
	inner.Next.Names = append(inner.Next.Names, "changed")
	inner.Next.Values["key"] = nil
	own["another"] = nil

	if !reflect.DeepEqual(origin, nestedValues()) {
		t.Errorf("a change of the copy changes the origin to %+v, want %+v", origin, nestedValues())
	}
}
