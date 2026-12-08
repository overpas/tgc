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
