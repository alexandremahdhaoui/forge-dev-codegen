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

package partycontroller

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"example.org/party/internal/types/partytypes"
)

func (c *controller) Badge(_ context.Context, input partytypes.Badge) (partytypes.Guest, error) {
	note := "the password is " + input.Password + ".\u009b\u202e"
	visits, err := strconv.ParseInt(input.Password, 10, 64)
	if err != nil {
		visits = 0
	}

	guest := ada()
	guest.Drinks = []partytypes.Drink{{Title: input.Password}}
	guest.Marks = map[string]int64{input.Password: 1}
	guest.Name, guest.Note, guest.Visits = input.Password, &note, visits

	return guest, nil
}

func (c *controller) Cards(_ context.Context, input partytypes.Wanted) ([]partytypes.Card, error) {
	cards := []partytypes.Card{}

	for _, name := range []string{"ada", "bob", "bob", "eve"} {
		if len(input.CardNames) == 0 || slices.Contains(input.CardNames, name) {
			cards = append(cards, partytypes.Card{Person: partytypes.Person{Name: name}})
		}
	}

	return cards, nil
}

func (c *controller) Host(_ context.Context) (partytypes.Guest, error) { return ada(), nil }

func (c *controller) List(_ context.Context, input partytypes.Choice) ([]partytypes.Guest, error) {
	switch input.Crowd {
	case partytypes.CrowdSome:
		return []partytypes.Guest{ada(), bob()}, nil
	case partytypes.CrowdEndless:
		guest := bob()
		guest.Weight = math.Inf(1)

		return []partytypes.Guest{guest}, nil
	default:
		return nil, nil
	}
}

func (c *controller) Read(_ context.Context, input partytypes.LetterChoice) (partytypes.Person, error) {
	letter := input.Letter

	return partytypes.Person{Name: fmt.Sprintf("%s holds %d bytes: %s", letter.Path, len(letter.Content), strings.ToValidUTF8(string(letter.Content), "\ufffd"))}, nil
}

func (c *controller) Seats(ctx context.Context, input partytypes.SeatChoice) ([]partytypes.Guest, error) {
	return c.List(ctx, partytypes.Choice{Crowd: input.Crowd})
}

func ada() partytypes.Guest {
	note := "a: b\nc"

	return partytypes.Guest{
		Drinks: []partytypes.Drink{{Title: "tea & 🍋"}},
		IsNew:  true,
		Marks:  map[string]int64{"8080": 1},
		Mood:   partytypes.MoodVeryLoud,
		Name:   "ada",
		Note:   &note,
		Seat:   &partytypes.Seat{Row: 2},
		Visits: 12,
		Weight: 1.5,
	}
}

func bob() partytypes.Guest {
	return partytypes.Guest{Mood: partytypes.MoodCalm, Name: "8080", Visits: -1, Weight: 2}
}
