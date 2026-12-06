package main

import (
	"os"
	"strconv"

	"github.com/overpas/tgc/internal/provision"
)

const errNoAPIID notice = "TGC_API_ID and TGC_API_HASH are not set. " +
	"Source builds need the app id and hash from https://my.telegram.org. " +
	"Set both in the environment and run tgc again"

func accountOptions(term terminal) (provision.Options, error) {
	appID, err := strconv.Atoi(os.Getenv("TGC_API_ID"))
	hash := os.Getenv("TGC_API_HASH")

	if err != nil || appID == 0 || hash == "" {
		return provision.Options{}, errNoAPIID
	}

	return provision.Options{
		APIID: appID, APIHash: hash, Notify: term.notify, NoUpdates: false,
	}, nil
}
