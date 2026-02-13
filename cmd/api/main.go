package main

import (
    "context"
    "log"
    "net/http"
    "time"

    "agentexchange/internal/config"
    "agentexchange/internal/db"
    httpapi "agentexchange/internal/http"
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

    srv := httpapi.NewServer(dbConn)
    h := srv.Router()

    server := &http.Server{
        Addr:              ":" + cfg.HTTPPort,
        Handler:           h,
        ReadHeaderTimeout: 5 * time.Second,
    }

    log.Printf("API listening on :%s", cfg.HTTPPort)
    if err := server.ListenAndServe(); err != nil {
        log.Fatalf("server error: %v", err)
    }
}
