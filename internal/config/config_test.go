package config

import (
	"testing"
)

func TestLoad_Defaults(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("DOWNLOADS_ROOT", "")
	t.Setenv("API_TOKEN", "")
	t.Setenv("MAX_UPLOAD_SIZE", "")

	cfg, err := Load("test", nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != defaultPort {
		t.Errorf("port: want %d, got %d", defaultPort, cfg.Port)
	}
	if cfg.DownloadsRoot != defaultDownloadsRoot {
		t.Errorf("root: want %q, got %q", defaultDownloadsRoot, cfg.DownloadsRoot)
	}
	if cfg.APIToken != "" {
		t.Errorf("token: want empty, got %q", cfg.APIToken)
	}
	if cfg.MaxUploadSize != defaultMaxUploadSize {
		t.Errorf("max size: want %d, got %d", defaultMaxUploadSize, cfg.MaxUploadSize)
	}
}

func TestLoad_EnvOverridesDefaults(t *testing.T) {
	t.Setenv("PORT", "9000")
	t.Setenv("DOWNLOADS_ROOT", "/tmp/dl")
	t.Setenv("API_TOKEN", "secret")
	t.Setenv("MAX_UPLOAD_SIZE", "1024")

	cfg, err := Load("test", nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != 9000 || cfg.DownloadsRoot != "/tmp/dl" || cfg.APIToken != "secret" || cfg.MaxUploadSize != 1024 {
		t.Errorf("env not applied: %+v", cfg)
	}
}

func TestLoad_FlagsOverrideEnv(t *testing.T) {
	t.Setenv("PORT", "9000")
	t.Setenv("DOWNLOADS_ROOT", "/tmp/dl")
	t.Setenv("API_TOKEN", "envtoken")
	t.Setenv("MAX_UPLOAD_SIZE", "1024")

	cfg, err := Load("test", []string{
		"-port=7777",
		"-downloads-root=/var/data",
		"-api-token=flagtoken",
		"-max-upload-size=2048",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != 7777 {
		t.Errorf("flag port not applied: %d", cfg.Port)
	}
	if cfg.DownloadsRoot != "/var/data" {
		t.Errorf("flag root not applied: %q", cfg.DownloadsRoot)
	}
	if cfg.APIToken != "flagtoken" {
		t.Errorf("flag token not applied: %q", cfg.APIToken)
	}
	if cfg.MaxUploadSize != 2048 {
		t.Errorf("flag max size not applied: %d", cfg.MaxUploadSize)
	}
}

func TestLoad_InvalidPortEnv(t *testing.T) {
	t.Setenv("PORT", "notanum")
	if _, err := Load("test", nil); err == nil {
		t.Fatal("expected error for bad PORT env")
	}
}

func TestLoad_PortOutOfRange(t *testing.T) {
	if _, err := Load("test", []string{"-port=70000"}); err == nil {
		t.Fatal("expected error for out-of-range port")
	}
}
