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

package staffcontroller

import (
	"context"
	"strconv"
	"strings"

	"example.org/hotel/internal/types/hoteltypes"
)

func (c *controller) FindStay(_ context.Context, input hoteltypes.Question) (hoteltypes.Stay, error) {
	stay := hoteltypes.Stay{State: hoteltypes.StayStateBooked, Wishes: map[string]string{}}

	for i, text := range input.Texts {
		stay.Wishes[text] = strconv.Itoa(i)
	}

	return stay, nil
}

func (c *controller) ListRooms(_ context.Context, input hoteltypes.Question) ([]hoteltypes.Room, error) {
	rooms := []hoteltypes.Room{}

	for i, number := range input.Texts {
		price, err := strconv.ParseInt(number, 10, 64)
		if err != nil {
			price = -1
		}

		room := hoteltypes.Room{Number: number, Kind: hoteltypes.RoomKindDouble, Floor: int64(i), PricePerNight: price, Tidy: i%2 == 0}

		if temperature, err := strconv.ParseFloat(number, 64); err == nil && !strings.ContainsAny(number, "_xX") {
			room.Temperature = &temperature
		}

		rooms = append(rooms, room)
	}

	return rooms, nil
}

func (c *controller) ListStays(_ context.Context, input hoteltypes.Question) ([]hoteltypes.Stay, error) {
	stays := []hoteltypes.Stay{}

	for i, text := range input.Texts {
		stay := hoteltypes.Stay{
			Id: text, Room: "12", Guest: hoteltypes.Guest{Name: text}, LastDay: "2026-12-27", State: hoteltypes.StayStateInHouse,
			Wishes: map[string]string{text: text, "pillow": "soft"},
		}

		if i%2 == 0 {
			stay.WakeUpAt = &text
			stay.Companions = []hoteltypes.Guest{{Id: text, Name: "ada"}, {Name: text}}
			stay.WishesOfEachDay = []map[string]string{{text: text, "a": text}, {}}
			stay.Seats = [][]string{{text, "b"}, {}, {text}}
			stay.Notes = []*string{&text, nil}
		}

		stays = append(stays, stay)
	}

	return stays, nil
}
