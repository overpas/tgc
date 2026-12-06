//go:build !standin

package provision

import (
	"context"
	"fmt"
	"time"

	"github.com/gotd/td/tgerr"
)

const floodTries = 4

func (a *telegramAccount) retry(ctx context.Context, call func() error) error {
	for try := 1; ; try++ {
		err := call()

		wait, flooded := tgerr.AsFloodWait(err)
		if !flooded || try == floodTries {
			return err
		}

		a.notify(fmt.Sprintf("Telegram asks to wait %v. Setup waits and continues.", wait))

		err = a.sleep(ctx, wait+time.Second)
		if err != nil {
			return err
		}
	}
}
