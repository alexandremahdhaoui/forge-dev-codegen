package slipcontroller

import (
	"context"
	"errors"
	"fmt"

	"example.org/players/internal/adapter/googleverifieradapter"
	"example.org/players/internal/types/placesclienttypes"
	"example.org/players/internal/types/playerstypes"
)

func (c *controller) CheckToken(ctx context.Context, ports Ports, input playerstypes.Token) (playerstypes.Identity, error) {
	identity, err := ports.GoogleVerifier.Verify(ctx, input.Token)

	var refused *googleverifieradapter.GoogleVerifierError
	if errors.As(err, &refused) && refused.Cause == nil {
		return identity, playerstypes.NewTokenIsRefused(refused.Refusal)
	}

	return identity, err
}

func (c *controller) FindPlace(ctx context.Context, ports Ports, input playerstypes.Place) (playerstypes.Place, error) {
	found, err := ports.PlacesClient.GetPlace(ctx, placesclienttypes.GetPlaceRequest{Name: input.Name})

	return playerstypes.Place{Name: found.Name}, err
}

func (c *controller) Echo(_ context.Context, _ Ports, input playerstypes.EchoSlip) (playerstypes.Slip, error) {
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
