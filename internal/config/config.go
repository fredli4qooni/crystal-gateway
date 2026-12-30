package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	HTTPPort               string
	MLGRPCAddr             string
	StorageMode            string
	PostgresDSN            string
	CacheMode              string
	RedisAddr              string
	RedisPassword          string
	JWTSecret              string
	JWTTTLHours            int
	CORSOrigins            []string
	RateLimitRPM           int
	SeedFrontlinerPassword string
	SeedReviewerPassword   string
	SeedAdminPassword      string
}

func Load() Config {
	return Config{
		HTTPPort:               getEnv("HTTP_PORT", "8080"),
		MLGRPCAddr:             getEnv("ML_GRPC_ADDR", "localhost:50051"),
		StorageMode:            strings.ToLower(getEnv("STORAGE_MODE", "postgres")),
		PostgresDSN:            getEnv("POSTGRES_DSN", "postgres://crystal:crystal_secret@localhost:5432/crystal_ai?sslmode=disable"),
		CacheMode:              strings.ToLower(getEnv("CACHE_MODE", "redis")),
		RedisAddr:              getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:          getEnv("REDIS_PASSWORD", ""),
		JWTSecret:              getEnv("JWT_SECRET", "crystal-ai-dev-jwt-secret-change-in-production"),
		JWTTTLHours:            getEnvInt("JWT_TTL_HOURS", 12),
		CORSOrigins:            splitCSV(getEnv("CORS_ORIGINS", "http://localhost:5173,http://localhost:3000")),
		RateLimitRPM:           getEnvInt("RATE_LIMIT_RPM", 120),
		SeedFrontlinerPassword: getEnv("SEED_FRONTLINER_PASSWORD", "CrystalFront!2026"),
		SeedReviewerPassword:   getEnv("SEED_REVIEWER_PASSWORD", "CrystalReview!2026"),
		SeedAdminPassword:      getEnv("SEED_ADMIN_PASSWORD", "CrystalAdmin!2026"),
	}
}

func getEnv(key, fallback string) string {
	val := strings.TrimSpace(os.Getenv(key))
	if val == "" {
		return fallback
	}
	return val
}

func getEnvInt(key string, fallback int) int {
	val := strings.TrimSpace(os.Getenv(key))
	if val == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(val)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
