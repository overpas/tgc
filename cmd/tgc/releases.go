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

func watchReleases(ctx context.Context, term terminal, dir store.Dir, ownerMessages chan<- string) {
	if version == devVersion {
		return
	}

	checkRelease(ctx, term, dir, ownerMessages)

	ticker := time.NewTicker(checkPeriod)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			checkRelease(ctx, term, dir, ownerMessages)
		case <-ctx.Done():
			return
		}
	}
}

func checkRelease(ctx context.Context, term terminal, dir store.Dir, ownerMessages chan<- string) {
	latest, err := release.Default(ctx).Latest(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(term.stdout, "Cannot look for a new version: %v\n", err)

		return
	}

	announce(ctx, term, dir, version, latest, ownerMessages)
}

type releaseChecks interface {
	LoadReleaseCheck() (store.ReleaseCheck, error)
	SaveReleaseCheck(check store.ReleaseCheck) error
}

func announce(
	ctx context.Context, term terminal, checks releaseChecks, current, latest string,
	ownerMessages chan<- string,
) {
	saved, err := checks.LoadReleaseCheck()
	if err != nil {
		_, _ = fmt.Fprintf(term.stdout, "Cannot read the last version that was found: %v\n", err)

		return
	}

	saved.Latest = latest

	newer, err := release.Newer(latest, current)
	if err == nil && newer && saved.Notified != latest {
		select {
		case ownerMessages <- availableText(latest) + " Run tgc update at the Mac.":
			saved.Notified = latest
		case <-ctx.Done():
		}
	}

	err = checks.SaveReleaseCheck(saved)
	if err != nil {
		_, _ = fmt.Fprintf(term.stdout, "Cannot save the version that was found: %v\n", err)
	}
}
