package main

import (
	"context"
	"fmt"
	"time"

	"github.com/overpas/tgc/internal/release"
	"github.com/overpas/tgc/internal/store"
)

const checkPeriod = 6 * time.Hour

func availableText(latest string) string {
	return "tgc " + latest + " is available."
}

func watchReleases(ctx context.Context, term terminal, dir store.Dir, ownerTexts chan<- string) {
	if version == devVersion {
		return
	}

	checkRelease(ctx, term, dir, ownerTexts)

	ticker := time.NewTicker(checkPeriod)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			checkRelease(ctx, term, dir, ownerTexts)
		case <-ctx.Done():
			return
		}
	}
}

func checkRelease(ctx context.Context, term terminal, dir store.Dir, ownerTexts chan<- string) {
	latest, err := release.Default(ctx).Latest(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(term.stdout, "Cannot look for a new version: %v\n", err)

		return
	}

	announce(ctx, term, dir, version, latest, ownerTexts)
}

func announce(
	ctx context.Context, term terminal, dir store.Dir, current, latest string,
	ownerTexts chan<- string,
) {
	saved, err := dir.LoadReleaseCheck()
	if err != nil {
		_, _ = fmt.Fprintf(term.stdout, "Cannot read the last version that was found: %v\n", err)

		return
	}

	saved.Latest = latest

	newer, err := release.Newer(latest, current)
	if err == nil && newer && saved.Notified != latest {
		select {
		case ownerTexts <- availableText(latest) + " Run tgc update at the Mac.":
			saved.Notified = latest
		case <-ctx.Done():
		}
	}

	err = dir.SaveReleaseCheck(saved)
	if err != nil {
		_, _ = fmt.Fprintf(term.stdout, "Cannot save the version that was found: %v\n", err)
	}
}
