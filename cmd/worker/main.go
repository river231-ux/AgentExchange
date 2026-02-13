package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"agentexchange/internal/config"
	"agentexchange/internal/db"
	"agentexchange/internal/worker"
)

func main() {
	cfg := config.Load()
	if cfg.DatabaseURL == "" {
		log.Fatal("DATABASE_URL is required")
	}

	ctx := context.Background()
	dbConn, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("db connect: %v", err)
	}
	defer dbConn.Close()

	w := worker.New(dbConn, cfg)

	// run once on startup
	go w.RunMatchOnce(ctx)
	go w.RunPendingOnce(ctx)
	go w.RunOfflineOnce(ctx)

	// schedule matching every 5 minutes
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			w.RunMatchOnce(ctx)
		}
	}()

	// retry pending notifications every 1 minute
	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			w.RunPendingOnce(ctx)
		}
	}()

	// update offline status every 1 minute
	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			w.RunOfflineOnce(ctx)
		}
	}()

	// daily capability tests (stub)
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			log.Println("[worker] daily capability test tick")
		}
	}()

	http.HandleFunc("/worker/health", func(wr http.ResponseWriter, r *http.Request) {
		wr.WriteHeader(http.StatusOK)
		_, _ = wr.Write([]byte("ok"))
	})

	addr := ":" + cfg.WorkerPort
	log.Printf("Worker listening on %s", addr)
	if err := http.ListenAndServe(addr, nil); err != nil {
		log.Fatalf("worker error: %v", err)
	}
}
