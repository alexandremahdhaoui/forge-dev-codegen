package slipcontroller

import (
	"context"
	"errors"
	"fmt"

	"example.org/players/internal/adapter/googleverifieradapter"
	"example.org/players/internal/types/playerstypes"
)

func (c *controller) CheckToken(ctx context.Context, input playerstypes.Token) (playerstypes.Identity, error) {
	identity, err := c.googleVerifier.Verify(ctx, input.Token)

	var refused *googleverifieradapter.GoogleVerifierError
	if errors.As(err, &refused) && refused.Cause == nil {
		return identity, playerstypes.NewTokenIsRefused(refused.Refusal)
	}

	return identity, err
}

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
