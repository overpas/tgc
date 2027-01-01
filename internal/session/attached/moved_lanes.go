package attached

import (
	"context"
	"maps"

	"github.com/overpas/tgc/internal/session/owned"
)

type movedLane struct {
	sessionID string
	pending   int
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

	d.moved[key] = movedLane{sessionID: sessionID, pending: d.moved[key].pending + 1}
}

func (d *Driver) settleLane(key string, result CommandResult) {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	moved := d.moved[key]
	moved.pending--

	if result.Entered && result.SessionID != "" {
		moved.sessionID = result.SessionID
	}

	if moved.pending == 0 && moved.sessionID == key {
		delete(d.moved, key)

		return
	}

	d.moved[key] = moved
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

func (d *Driver) keyAfter(key, sessionID string) string {
	for _, pid := range owned.LiveRecordPIDs(d.home) {
		if found, ok := d.read(pid); ok && found.SessionID == sessionID && owned.ProcessAlive(pid) {
			return found.key()
		}
	}

	return key
}
