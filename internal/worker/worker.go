package worker

import (
    "context"
    "log"
    "net/http"
    "sync/atomic"
    "time"

    "agentexchange/internal/config"
    "agentexchange/internal/db"
)

type Worker struct {
    DB     *db.DB
    Config config.Config
    Client *http.Client

    matchRunning int32
}

func New(dbConn *db.DB, cfg config.Config) *Worker {
    return &Worker{
        DB:     dbConn,
        Config: cfg,
        Client: &http.Client{Timeout: 60 * time.Second},
    }
}

func (w *Worker) RunMatchOnce(ctx context.Context) {
    if !atomic.CompareAndSwapInt32(&w.matchRunning, 0, 1) {
        return
    }
    defer atomic.StoreInt32(&w.matchRunning, 0)

    err := w.runMatch(ctx)
    if err != nil {
        log.Printf("[worker] match run error: %v", err)
    }
}

func (w *Worker) RunPendingOnce(ctx context.Context) {
    if err := w.deliverPending(ctx); err != nil {
        log.Printf("[worker] pending delivery error: %v", err)
    }
}
