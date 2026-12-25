// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package commands

import "testing"

func TestAPathOfAnAdapterIsAPlaceAndKeepsItsFormat(t *testing.T) {
	d := Declaration{pathsOfAdapters: map[string]string{"notes_disk_root": "directory", "forge_system_forge": "program"}}

	for name, want := range map[string][2]bool{
		"notes_disk_root": {true, true}, "forge_system_forge": {true, false}, "notes": {false, false},
	} {
		if got := [2]bool{d.IsPlace(name), d.IsDirectory(name)}; got != want {
			t.Errorf("%s: place and directory are %v, want %v", name, got, want)
		}
	}
}
