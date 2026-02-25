package config

import (
	"log"
	"os"
)

// Config holds all server configuration loaded from environment variables.
type Config struct {
	DBPath       string
	Addr         string
	TemplateDir  string
	DisableCache bool
	EnableGzip   bool
}

// Load reads configuration from environment variables with sensible defaults.
func Load() Config {
	cfg := Config{
		DBPath:       envOr("DB_PATH", "materials.db"),
		Addr:         envOr("ADDR", ":8080"),
		TemplateDir:  envOr("TEMPLATE_DIR", "web/templates"),
		DisableCache: os.Getenv("DISABLE_CACHE") == "true",
		EnableGzip:   os.Getenv("ENABLE_GZIP") == "true",
	}

	if cfg.DisableCache {
		log.Println("Cache DISABLED via DISABLE_CACHE=true")
	}
	if cfg.EnableGzip {
		log.Println("Gzip compression ENABLED via ENABLE_GZIP=true")
	}

	return cfg
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
