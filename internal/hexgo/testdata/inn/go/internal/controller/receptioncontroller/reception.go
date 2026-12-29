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

package receptioncontroller

import (
	"context"
	"strconv"

	"example.org/inn/internal/types/inntypes"
)

func (c *controller) Gather(ctx context.Context, ports Ports, input inntypes.Names) (inntypes.Outcomes, error) {
	visits, outcomes := visitsOf(input.Names), inntypes.Outcomes{}

	for i, result := range ports.Meetings.CallInParallel(ctx, visits) {
		outcomes.Outcomes = append(outcomes.Outcomes, outcomeOf(visits[i], result.Answer, result.Err))
	}

	return outcomes, nil
}

func (c *controller) Simulate(ctx context.Context, ports Ports, input inntypes.Party) (inntypes.Outcomes, error) {
	rooms := []inntypes.Room{}
	for number := range input.Rooms {
		rooms = append(rooms, inntypes.Room{Id: strconv.FormatInt(number+1, 10), State: inntypes.RoomStateFree})
	}

	for _, result := range ports.Openings.CallInParallel(ctx, rooms) {
		if result.Err != nil {
			return inntypes.Outcomes{}, result.Err
		}
	}

	visits, outcomes := visitsOf(input.Names), inntypes.Outcomes{}

	for i, result := range ports.Guests.CallInParallel(ctx, visits) {
		outcomes.Outcomes = append(outcomes.Outcomes, outcomeOf(visits[i], result.Answer, result.Err))
	}

	return outcomes, nil
}

func visitsOf(names []string) []inntypes.Visit {
	visits := []inntypes.Visit{}
	for _, name := range names {
		visits = append(visits, inntypes.Visit{Guest: name, Party: int64(len(names))})
	}

	return visits
}

func outcomeOf(visit inntypes.Visit, booking inntypes.Booking, err error) inntypes.Outcome {
	if err != nil {
		return inntypes.Outcome{Guest: visit.Guest, Failure: inntypes.TypeOf(err)}
	}

	return inntypes.Outcome{Guest: booking.Guest, Room: booking.Room}
}
