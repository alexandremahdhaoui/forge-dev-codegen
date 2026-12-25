package parkingcontroller

import (
	"context"
	"fmt"
	"time"

	"example.org/parking/internal/adapter/boardadapter"
	"example.org/parking/internal/types/parkingtypes"
)

type Parking struct {
	board  boardadapter.Board
	taken  map[string]map[string]bool
	closed map[string]bool
}

func NewParking(b boardadapter.Board) *Parking {
	return &Parking{board: b, taken: map[string]map[string]bool{}, closed: map[string]bool{}}
}

func (p *Parking) sensorArrived(reading parkingtypes.Reading) bool {
	places := p.taken[reading.Level]
	if places == nil {
		places = map[string]bool{}
		p.taken[reading.Level] = places
	}

	before, known := places[reading.Place]
	places[reading.Place] = reading.Taken

	return !known || before != reading.Taken
}

func (p *Parking) closureArrived(closure parkingtypes.Closure) bool {
	before := p.closed[closure.Level]
	p.closed[closure.Level] = closure.Closed

	return before != closure.Closed
}

func (p *Parking) wantedDisplay() (parkingtypes.Display, error) {
	if len(p.taken) == 0 {
		return parkingtypes.Display{}, Wait{Reason: "no sensor has reported yet", After: time.Minute}
	}

	display := parkingtypes.Display{FreePlaces: map[string]int{}}

	for level, places := range p.taken {
		if p.closed[level] {
			continue
		}

		display.FreePlaces[level] = 0

		for _, taken := range places {
			if !taken {
				display.FreePlaces[level]++
			}
		}
	}

	return display, nil
}

func (p *Parking) writeDisplay(ctx context.Context, display parkingtypes.Display) error {
	if err := p.board.Show(ctx, display); err != nil {
		return fmt.Errorf("showing the free places: %w", err)
	}

	return nil
}
