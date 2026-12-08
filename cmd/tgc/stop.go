package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/overpas/tgc/internal/background"
)

const (
	notBackground = "tgc does not run in the background."
	stopsSoonText = "tgc stops in the background in a moment."
)

func stopBackground(ctx context.Context, term terminal) error {
	state, checkErr := background.Inspect(ctx)
	if checkErr == nil && !state.Loaded {
		return say(term, notBackground)
	}

	err := unloadRun(ctx, term, state)
	if err != nil {
		if ctx.Err() != nil {
			return errors.Join(err, notice(stopsSoonText))
		}

		var checkFailure error
		if checkErr != nil {
			checkFailure = fmt.Errorf("check the background run: %w", checkErr)
		}

		return errors.Join(
			checkFailure,
			err,
			notice(background.TurnOffGuide),
		)
	}

	return say(term, stoppedStartText)
}
