// Package config loads service configuration from environment variables and
// command-line flags. Flags override env vars; env vars override defaults.
package config

import (
	"flag"
	"fmt"
	"os"
	"strconv"
)

const (
	defaultPort          = 8080
	defaultDownloadsRoot = "./downloads"
	// 100 MiB default cap on the compressed upload size.
	defaultMaxUploadSize int64 = 100 * 1024 * 1024
)

// Config holds the resolved runtime configuration.
type Config struct {
	Port          int
	DownloadsRoot string
	APIToken      string
	MaxUploadSize int64
}

// Load resolves config from env then overrides with flags parsed from args.
// progName is typically os.Args[0]; args is os.Args[1:].
func Load(progName string, args []string) (*Config, error) {
	cfg := &Config{
		Port:          defaultPort,
		DownloadsRoot: defaultDownloadsRoot,
		MaxUploadSize: defaultMaxUploadSize,
	}

	// Env first.
	if v := os.Getenv("PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("invalid PORT env: %w", err)
		}
		cfg.Port = p
	}
	if v := os.Getenv("DOWNLOADS_ROOT"); v != "" {
		cfg.DownloadsRoot = v
	}
	if v := os.Getenv("API_TOKEN"); v != "" {
		cfg.APIToken = v
	}
	if v := os.Getenv("MAX_UPLOAD_SIZE"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid MAX_UPLOAD_SIZE env: %w", err)
		}
		cfg.MaxUploadSize = n
	}

	// Flags override.
	fs := flag.NewFlagSet(progName, flag.ContinueOnError)
	port := fs.Int("port", cfg.Port, "listen port (overrides PORT env)")
	root := fs.String("downloads-root", cfg.DownloadsRoot, "downloads root directory (overrides DOWNLOADS_ROOT env)")
	token := fs.String("api-token", cfg.APIToken, "API token; if set, requires X-Api-Token header (overrides API_TOKEN env)")
	maxSize := fs.Int64("max-upload-size", cfg.MaxUploadSize, "max compressed upload size in bytes (overrides MAX_UPLOAD_SIZE env)")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	cfg.Port = *port
	cfg.DownloadsRoot = *root
	cfg.APIToken = *token
	cfg.MaxUploadSize = *maxSize

	if cfg.Port < 1 || cfg.Port > 65535 {
		return nil, fmt.Errorf("port out of range: %d", cfg.Port)
	}
	if cfg.DownloadsRoot == "" {
		return nil, fmt.Errorf("downloads root must not be empty")
	}
	if cfg.MaxUploadSize <= 0 {
		return nil, fmt.Errorf("max upload size must be positive, got %d", cfg.MaxUploadSize)
	}
	return cfg, nil
}
