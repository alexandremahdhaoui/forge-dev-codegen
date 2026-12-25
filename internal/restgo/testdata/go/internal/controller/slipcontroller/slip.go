package slipcontroller

import (
	"context"
	"fmt"

	"example.org/players/internal/types/playerstypes"
)

func (c *controller) Echo(_ context.Context, input playerstypes.EchoSlip) (playerstypes.Slip, error) {
	lang := "None"
	if input.Lang != nil {
		lang = fmt.Sprintf("Some(%q)", *input.Lang)
	}

	return playerstypes.Slip{
		Text:     input.State + " " + input.Text + " " + lang,
		Pinned:   input.Pinned,
		Mood:     input.Mood,
		Count:    input.Count,
		Tags:     input.Tags,
		Place:    input.Place,
		Remark:   input.Remark,
		Nickname: input.Nickname,
	}, nil
}
