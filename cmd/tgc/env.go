package main

import (
	"os"
	"strconv"
	"time"

	"github.com/overpas/tgc/internal/background"
	"github.com/overpas/tgc/internal/provision"
)

const (
	appIDName   = "TGC_API_ID"
	appHashName = "TGC_API_HASH"
	answerWait  = 30 * time.Second
)

const errNoAPIID notice = "TGC_API_ID and TGC_API_HASH are not set. " +
	"Source builds need the app id and hash from https://my.telegram.org. " +
	"Set both in the environment and run tgc again"

func appCredentials() (string, string) {
	appID, hash := os.Getenv(appIDName), os.Getenv(appHashName)
	if appID != "" || hash != "" {
		return appID, hash
	}

	home, err := os.UserHomeDir()
	if err == nil {
		agent, found, readErr := background.Read(home)
		if readErr == nil && found {
			appID, hash = agent.Environment[appIDName], agent.Environment[appHashName]
			if appID != "" && hash != "" {
				return appID, hash
			}
		}
	}

	return embeddedCredentials()
}

func accountOptions(term terminal) (provision.Options, error) {
	rawID, hash := appCredentials()

	appID, err := strconv.Atoi(rawID)
	if err != nil || appID == 0 || hash == "" {
		return provision.Options{}, errNoAPIID
	}

	return provision.Options{
		APIID: appID, APIHash: hash, Notify: term.notify, NoUpdates: false, AnswerWait: answerWait,
	}, nil
}

func agentEnvironment(options provision.Options) map[string]string {
	environment := map[string]string{"PATH": os.Getenv("PATH")}

	lang := os.Getenv("LANG")
	if lang != "" {
		environment["LANG"] = lang
	}

	embeddedID, embeddedHash := embeddedCredentials()
	if strconv.Itoa(options.APIID) == embeddedID && options.APIHash == embeddedHash {
		return environment
	}

	if options.APIID != 0 {
		environment[appIDName] = strconv.Itoa(options.APIID)
	}

	if options.APIHash != "" {
		environment[appHashName] = options.APIHash
	}

	return environment
}
