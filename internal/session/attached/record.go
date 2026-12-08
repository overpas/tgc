package attached

import (
	"strings"

	"github.com/overpas/tgc/internal/session/owned"
)

const derivedName = "derived"

type record struct {
	owned.LiveRecord
}

func (r record) title() string {
	if r.NameSource == derivedName {
		return ""
	}

	return strings.TrimSpace(r.Name)
}

func (r record) placeholderName() string {
	if r.NameSource == derivedName {
		return strings.TrimSpace(r.Name)
	}

	return ""
}

func (r record) key() string {
	if r.HostSessionID != "" {
		return r.HostSessionID
	}

	return r.SessionID
}
