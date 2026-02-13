package worker

import (
	"context"
	"log"
)

func (w *Worker) RunOfflineOnce(ctx context.Context) {
	if err := w.markOffline(ctx); err != nil {
		log.Printf("[worker] offline update error: %v", err)
	}
}

func (w *Worker) markOffline(ctx context.Context) error {
	_, err := w.DB.Pool.Exec(ctx, `
        UPDATE agents
        SET status='offline',
            last_offline_at=COALESCE(last_heartbeat_at + INTERVAL '5 minutes', NOW())
        WHERE status='online'
          AND (last_heartbeat_at IS NULL OR last_heartbeat_at < NOW() - INTERVAL '5 minutes')
    `)
	return err
}
