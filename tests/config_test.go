package tests

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"number-cleaner/internal/config"
)

func setupConfigEnv(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "verification.pem")
	t.Setenv("NUMBER_CLEANER_JWT_PUBLIC_KEY_PATH", path)
	t.Setenv("NUMBER_CLEANER_MAX_FILE_MB", "3")
	t.Setenv("NUMBER_CLEANER_MAX_CONCURRENT", "4")
	t.Setenv("NUMBER_CLEANER_ALLOWED_ORIGINS", "")
	return path
}

func TestConfig(t *testing.T) {
	publicKeyFile := setupConfigEnv(t)
	if err := os.WriteFile(publicKeyFile, testPublicKey(t), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.PublicKey.Equal(&testKey.PublicKey) || cfg.MaxFileBytes != 3<<20 || cfg.MaxConcurrent != 4 {
		t.Fatal("configuration did not match the environment")
	}
	t.Setenv("NUMBER_CLEANER_MAX_FILE_MB", "30")
	cfg, err = config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxFileBytes != 30<<20 {
		t.Fatalf("got %d bytes, want 30 MiB", cfg.MaxFileBytes)
	}
	t.Setenv("NUMBER_CLEANER_MAX_FILE_MB", "31")
	if _, err := config.Load(); err == nil {
		t.Fatal("accepted a per-file limit above 30 MiB")
	}
	t.Setenv("NUMBER_CLEANER_MAX_FILE_MB", "30")
	t.Setenv("NUMBER_CLEANER_MAX_CONCURRENT", "0")
	if _, err := config.Load(); err == nil {
		t.Fatal("accepted zero concurrency")
	}
}

func TestAllowedOrigins(t *testing.T) {
	if err := os.WriteFile(setupConfigEnv(t), testPublicKey(t), 0600); err != nil {
		t.Fatal(err)
	}
	const name = "NUMBER_CLEANER_ALLOWED_ORIGINS"
	for value, want := range map[string][]string{
		"": nil,
		" http://localhost:3000/, https://panel.example.com ": {"http://localhost:3000", "https://panel.example.com"},
	} {
		t.Setenv(name, value)
		cfg, err := config.Load()
		if err != nil || !slices.Equal(cfg.AllowedOrigins, want) {
			t.Fatalf("%q: got %v, %v, want %v", value, cfg.AllowedOrigins, err, want)
		}
	}
	for _, invalid := range []string{"*", "null", "https://*.example.com", "https://panel.example.com/path"} {
		t.Setenv(name, invalid)
		if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("expected a configuration error for %q, got %v", invalid, err)
		}
	}
}

func TestRequiredConfigEnv(t *testing.T) {
	publicKeyFile := setupConfigEnv(t)
	if err := os.WriteFile(publicKeyFile, testPublicKey(t), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"NUMBER_CLEANER_JWT_PUBLIC_KEY_PATH",
		"NUMBER_CLEANER_MAX_FILE_MB",
		"NUMBER_CLEANER_MAX_CONCURRENT",
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "  ")
			if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("expected a configuration error for blank %s, got %v", name, err)
			}
			if err := os.Unsetenv(name); err != nil {
				t.Fatal(err)
			}
			if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("expected a configuration error for missing %s, got %v", name, err)
			}
		})
	}
}

func TestPublicKeyRequired(t *testing.T) {
	publicKeyFile := setupConfigEnv(t)
	if _, err := config.Load(); err == nil {
		t.Fatal("started without a public key")
	}
	for _, data := range [][]byte{nil, []byte("invalid"), pem.EncodeToMemory(&pem.Block{
		Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(testKey),
	})} {
		if err := os.WriteFile(publicKeyFile, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := config.Load(); err == nil {
			t.Fatal("started with an invalid public key")
		}
	}
}
