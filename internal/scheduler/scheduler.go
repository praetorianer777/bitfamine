// Package scheduler runs due game ticks in the background.
package scheduler

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/praetorianer777/bitfamine/internal/game"
)

// Run checks for due ticks every interval until ctx ends. Errors, and even
// panics, are logged and retried on the next check: a single bad tick must not
// stop the clock for every round.
func Run(ctx context.Context, conn *sql.DB, interval time.Duration, log *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if ran, err := once(ctx, conn); err != nil {
			log.Error("tick failed", "err", err)
		} else if ran > 0 {
			log.Info("ran ticks", "count", ran)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func once(ctx context.Context, conn *sql.DB) (ran int, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return game.RunDueTicks(ctx, conn, time.Now(), game.MaxCatchUpTicks)
}
