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

package lsprust

import "testing"

func TestTwoPatternsMeetWhenOneFileFitsBoth(t *testing.T) {
	for _, tc := range []struct {
		a, b  string
		meets bool
	}{
		{"menu.yaml", "menu.yaml", true},
		{"*.yaml", "menu.yaml", true},
		{"a*.yaml", "*b.yaml", true},
		{"weeks/*.yaml", "*/one.yaml", true},
		{"*", "*", true},
		{"menu.yaml", "week.yaml", false},
		{"*.yaml", "weeks/one.yaml", false},
		{"a*.yaml", "b*.yaml", false},
		{"*.yaml", "*.json", false},
		{"menu.yaml", "menu.yaml.copy", false},
	} {
		if oneFileFitsBoth(tc.a, tc.b) != tc.meets || oneFileFitsBoth(tc.b, tc.a) != tc.meets {
			t.Errorf("%s and %s: wanted %t", tc.a, tc.b, tc.meets)
		}
	}
}
