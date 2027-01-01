package attached

import (
	"context"
	"maps"
	"slices"
)

type movedLane struct {
	sessionID string
	processID int
	pending   int
	follows   bool
}

type laneTarget struct {
	key       string
	sessionID string
	processID int
}

func (d *Driver) laneID(ctx context.Context, key string) (string, bool) {
	target, ok := d.laneTargetOf(ctx, key)

	return target.sessionID, ok
}

func (d *Driver) laneTargetOf(ctx context.Context, key string) (laneTarget, bool) {
	held, clearing := d.clearingLane(func(laneKey string, _ movedLane) bool { return laneKey == key })
	if clearing {
		return held, true
	}

	processID, sessionID, running := d.liveProcess(ctx, key)
	if running {
		held, clearing = d.clearingLane(func(_ string, moved movedLane) bool {
			return moved.processID == processID
		})
		if clearing {
			return held, true
		}

		return laneTarget{key: key, sessionID: sessionID, processID: processID}, true
	}

	d.mutex.Lock()
	defer d.mutex.Unlock()

	moved, found := d.moved[key]

	return laneTarget{key: key, sessionID: moved.sessionID, processID: moved.processID}, found
}

func (d *Driver) clearingLane(match func(string, movedLane) bool) (laneTarget, bool) {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	for key, moved := range d.moved {
		if moved.pending > 0 && match(key, moved) {
			return laneTarget{key: key, sessionID: moved.sessionID, processID: moved.processID}, true
		}
	}

	var none laneTarget

	return none, false
}

func (d *Driver) holdLane(target laneTarget) {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	moved, found := d.moved[target.key]
	if !found {
		moved.follows = target.key == target.sessionID
	}

	moved.sessionID = target.sessionID
	moved.processID = target.processID
	moved.pending++
	d.moved[target.key] = moved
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

	if moved.follows {
		return moved.sessionID
	}

	return key
}

func (d *Driver) keepLanes(live map[string]string) {
	sessionIDs := slices.Collect(maps.Values(live))

	d.mutex.Lock()
	defer d.mutex.Unlock()

	maps.DeleteFunc(d.moved, func(key string, moved movedLane) bool {
		return moved.pending == 0 &&
			(!slices.Contains(sessionIDs, moved.sessionID) || live[key] == moved.sessionID)
	})
}
