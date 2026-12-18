package config

import (
	"crypto/rsa"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

const maxFileMiB = 30

type Config struct {
	PublicKey     *rsa.PublicKey
	MaxFileBytes  int64
	MaxConcurrent int
}

func Load() (Config, error) {
	path, err := requiredEnv("NUMBER_CLEANER_JWT_PUBLIC_KEY_PATH")
	if err != nil {
		return Config{}, err
	}
	key, err := loadPublicKey(path)
	if err != nil {
		return Config{}, err
	}
	fileMB, err := positiveEnv("NUMBER_CLEANER_MAX_FILE_MB", maxFileMiB)
	if err != nil {
		return Config{}, err
	}
	parallel, err := positiveEnv("NUMBER_CLEANER_MAX_CONCURRENT", 32)
	if err != nil {
		return Config{}, err
	}
	return Config{PublicKey: key, MaxFileBytes: int64(fileMB) << 20, MaxConcurrent: parallel}, nil
}

func requiredEnv(name string) (string, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return value, nil
}

func positiveEnv(name string, max int) (int, error) {
	value, err := requiredEnv(name)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > max {
		return 0, fmt.Errorf("%s must be between 1 and %d", name, max)
	}
	return n, nil
}

func loadPublicKey(path string) (*rsa.PublicKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	key, err := jwt.ParseRSAPublicKeyFromPEM(data)
	if err != nil {
		return nil, fmt.Errorf("%s must contain a PEM-encoded RSA public key: %w", path, err)
	}
	return key, nil
}
