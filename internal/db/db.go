package db

import (
    "context"
    "time"

    "github.com/jackc/pgx/v5/pgxpool"
)

type DB struct {
    Pool *pgxpool.Pool
}

func Connect(ctx context.Context, url string) (*DB, error) {
    pool, err := pgxpool.New(ctx, url)
    if err != nil {
        return nil, err
    }
    ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
    defer cancel()
    if err := pool.Ping(ctx); err != nil {
        return nil, err
    }
    return &DB{Pool: pool}, nil
}

func (d *DB) Close() {
    if d != nil && d.Pool != nil {
        d.Pool.Close()
    }
}
