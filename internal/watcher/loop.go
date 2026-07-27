package watcher

import (
	"context"
	"time"
)

// RunLoop runs RunOnce on a cfg.PollInterval ticker until ctx is cancelled,
// reporting each pass to onTick (nil is accepted -- a caller that only
// wants the blocking behavior passes it). It always runs one pass
// immediately on entry rather than waiting out the first interval, so a
// freshly started watch begins collecting right away.
func RunLoop(ctx context.Context, cfg Config, onTick func(Summary, error)) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	interval := cfg.PollInterval
	if interval <= 0 {
		interval = 5 * time.Second
	}

	tick := func() {
		summary, err := RunOnce(cfg)
		if onTick != nil {
			onTick(summary, err)
		}
	}

	tick()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			tick()
		}
	}
}
