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

package restapi

func (s *Spec) FieldsThatAClientChecks() map[string][]Field {
	checked := map[string][]Field{}

	for name, fields := range s.FieldsByType() {
		for _, f := range fields {
			f.Type = withoutBoundsOfAText(f.Type)
			checked[name] = append(checked[name], f)
		}
	}

	return checked
}

func withoutBoundsOfAText(ft FieldType) FieldType {
	ft.Bounds.Enum, ft.Bounds.MinLength, ft.Bounds.MaxLength, ft.Bounds.Pattern = nil, nil, nil, nil

	if ft.Item != nil {
		item := withoutBoundsOfAText(*ft.Item)
		ft.Item = &item
	}

	return ft
}
