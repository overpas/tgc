package attached

import (
	"context"
	"maps"

	"github.com/overpas/tgc/internal/session/owned"
)

type movedLane struct {
	sessionID string
	pending   int
	follows   bool
}

func (d *Driver) laneID(ctx context.Context, key string) (string, bool) {
	sessionID, running := d.liveSessionID(ctx, key)
	if running {
		return sessionID, true
	}

	d.mutex.Lock()
	defer d.mutex.Unlock()

	moved, found := d.moved[key]

	return moved.sessionID, found
}

func (d *Driver) holdLane(key, sessionID string) {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	moved, found := d.moved[key]
	if !found {
		moved.follows = key == sessionID
	}

	moved.sessionID = sessionID
	moved.pending++
	d.moved[key] = moved
}

func (d *Driver) settleLane(key string, result CommandResult) string {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	moved := d.moved[key]
	moved.pending--

	if result.Entered && result.SessionID != "" {
		moved.sessionID = result.SessionID
	}

	if moved.pending == 0 && moved.sessionID == key {
		delete(d.moved, key)
	} else {
		d.moved[key] = moved
	}

	if moved.follows && result.SessionID != "" {
		return result.SessionID
	}

	return key
}

func (d *Driver) keepLanes(pids []int) {
	keys := map[string]string{}

	for _, pid := range pids {
		if found, ok := d.read(pid); ok && owned.ProcessAlive(pid) {
			keys[found.SessionID] = found.key()
		}
	}

	d.mutex.Lock()
	defer d.mutex.Unlock()

	maps.DeleteFunc(d.moved, func(key string, moved movedLane) bool {
		liveKey, running := keys[moved.sessionID]

		return moved.pending == 0 && (!running || liveKey == key)
	})
}
