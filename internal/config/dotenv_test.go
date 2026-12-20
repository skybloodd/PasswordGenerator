package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDotEnvReadsTokenAndKeepsExistingEnvironment(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("# local token\nTELEGRAM_BOT_TOKEN='test-token-value'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("TELEGRAM_BOT_TOKEN"); got != "test-token-value" {
		t.Fatalf("unexpected token loaded: %q", got)
	}
	t.Setenv("TELEGRAM_BOT_TOKEN", "from-shell")
	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("TELEGRAM_BOT_TOKEN"); got != "from-shell" {
		t.Fatalf("existing environment value was overridden: %q", got)
	}
}

func TestLoadDotEnvDoesNotExposeMalformedLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	secret := "must-not-appear-in-error"
	if err := os.WriteFile(path, []byte(secret), 0600); err != nil {
		t.Fatal(err)
	}
	err := LoadDotEnv(path)
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoadDotEnvMissingFileIsAllowed(t *testing.T) {
	if err := LoadDotEnv(filepath.Join(t.TempDir(), ".env")); err != nil {
		t.Fatal(err)
	}
}
