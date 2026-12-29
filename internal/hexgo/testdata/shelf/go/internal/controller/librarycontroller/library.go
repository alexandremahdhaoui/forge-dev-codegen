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

package librarycontroller

import (
	"context"

	"example.org/shelf/internal/types/runtypes"
	"example.org/shelf/internal/types/shelftypes"
)

func (c *controller) FindFirst(ctx context.Context, ports ReadOnlyPorts) (shelftypes.Medium, error) {
	media, err := c.ListMedia(ctx, ports, shelftypes.Place{})
	if err != nil {
		return shelftypes.Medium{}, err
	}

	return media[0], nil
}

func (c *controller) ListMedia(ctx context.Context, ports ReadOnlyPorts, input shelftypes.Place) ([]shelftypes.Medium, error) {
	documents, err := ports.Reads.ReadTypedDocumentsInShelfDir(ctx, runtypes.ReadTypedDocuments{Path: input.Path})
	if err != nil {
		return nil, err
	}

	media := []shelftypes.Medium{}
	for _, document := range documents {
		media = append(media, document.Document)
	}

	return media, nil
}
