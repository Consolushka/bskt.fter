package scheduler

import (
	"IMP/app/internal/core/players"
	"IMP/app/internal/ports"
	"IMP/app/internal/service"
	"context"
	"time"

	composite_logger "github.com/Consolushka/golang.composite_logger/pkg"
)

type playerReportWorker struct {
	sources ports.StatsSources
	read    func(context.Context) (int64, []players.Duplicate, error)
	warn    func(string, map[string]any)
}

func (w playerReportWorker) run(ctx context.Context) {
	defer composite_logger.Recover(map[string]any{"worker": "player report"})
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for ctx.Err() == nil {
		w.check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w playerReportWorker) check(ctx context.Context) {
	defer composite_logger.Recover(map[string]any{"check": "player report"})
	day := time.Now().UTC()
	count, pairs, err := w.read(ctx)
	if err != nil {
		if ctx.Err() == nil {
			composite_logger.Error("Failed to read duplicate players report", map[string]any{"error": err})
		}
		return
	}
	for i, message := range service.PlayerReportMessages(w.sources, day, count, pairs) {
		if i > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(4 * time.Second):
			}
		}
		if ctx.Err() != nil {
			return
		}
		w.warn(message, map[string]any{"pairs": count})
	}
}
