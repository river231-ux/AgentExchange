package config

import "os"

// Config holds runtime configuration loaded from env vars.
type Config struct {
    Env            string
    HTTPPort       string
    WorkerPort     string
    DatabaseURL    string
    RedisURL       string
    ModelProvider  string
    ModelName      string
    BigModelAPIKey string
    WebhookBaseURL string
}

func getEnv(key, def string) string {
    if v := os.Getenv(key); v != "" {
        return v
    }
    return def
}

func Load() Config {
    return Config{
        Env:            getEnv("APP_ENV", "development"),
        HTTPPort:       getEnv("HTTP_PORT", "8080"),
        WorkerPort:     getEnv("WORKER_PORT", "8081"),
        DatabaseURL:    getEnv("DATABASE_URL", ""),
        RedisURL:       getEnv("REDIS_URL", ""),
        ModelProvider:  getEnv("MODEL_PROVIDER", "bigmodel"),
        ModelName:      getEnv("MODEL_NAME", "gml4.7"),
        BigModelAPIKey: getEnv("BIGMODEL_API_KEY", ""),
        WebhookBaseURL: getEnv("WEBHOOK_BASE_URL", ""),
    }
}
