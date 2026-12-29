package playercontroller

import (
	"context"

	"example.org/players/internal/types/playerstypes"
)

func (c *controller) Put(_ context.Context, input playerstypes.PutPlayer) (playerstypes.Player, error) {
	return playerstypes.Player{
		Alias:        input.Alias,
		Part:         input.Part,
		Word:         input.Word,
		Blank:        input.Blank,
		Solid:        input.Solid,
		Punctuation:  input.Punctuation,
		Letters:      input.Letters,
		Remark:       input.Remark,
		Labels:       input.Labels,
		Homes:        input.Homes,
		Castle:       input.Castle,
		PlacesByName: input.PlacesByName,
		Scores:       input.Scores,
		Id:           input.Id,
		Born:         input.Born,
		SeenAt:       input.SeenAt,
		Photo:        input.Photo,
		Level:        input.Level,
		Steps:        input.Steps,
		Rank:         input.Rank,
		Score:        input.Score,
		Warmth:       input.Warmth,
		Share:        input.Share,
		Depth:        input.Depth,
		Friends:      input.Friends,
		Badges:       input.Badges,
		Position:     input.Position,
	}, nil
}
