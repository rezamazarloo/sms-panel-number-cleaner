package tests

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"testing"

	"number-cleaner/internal/config"
)

const publicKeyFile = "env/local/jwt-public.pem"

func setupLocalEnv(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("env/local", 0700); err != nil {
		t.Fatal(err)
	}
}

func TestConfig(t *testing.T) {
	t.Setenv("NUMBER_CLEANER_MAX_FILE_MB", "5")
	t.Setenv("NUMBER_CLEANER_MAX_CONCURRENT", "2")
	setupLocalEnv(t)
	if err := os.WriteFile(publicKeyFile, testPublicKey(t), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.PublicKey.Equal(&testKey.PublicKey) || cfg.MaxFileBytes != 5<<20 || cfg.MaxConcurrent != 2 {
		t.Fatal("unexpected local configuration")
	}
	t.Setenv("NUMBER_CLEANER_MAX_FILE_MB", "6")
	if _, err := config.Load(); err == nil {
		t.Fatal("accepted a per-file limit above 5 MiB")
	}
	t.Setenv("NUMBER_CLEANER_MAX_FILE_MB", "5")
	t.Setenv("NUMBER_CLEANER_MAX_CONCURRENT", "0")
	if _, err := config.Load(); err == nil {
		t.Fatal("accepted zero concurrency")
	}
}

func TestPublicKeyRequired(t *testing.T) {
	setupLocalEnv(t)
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
