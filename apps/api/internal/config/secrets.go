package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func Secret(name string) (string, error) {
	if value := os.Getenv(name); value != "" {
		return value, nil
	}
	path := os.Getenv(name + "_FILE")
	if path == "" {
		return "", nil
	}
	value, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s secret file", name)
	}
	return strings.TrimSpace(string(value)), nil
}

// PrepareDevelopmentSecrets initializes the optional local Compose key volume.
// Linking a complete file lets concurrent bootstrap runs keep the same key.
func PrepareDevelopmentSecrets() error {
	for _, name := range []string{"BITA_IDENTITY_SECRET", "BITA_PAYMENT_SETTINGS_KEY", "BITA_ARCAPTCHA_SETTINGS_KEY"} {
		path := os.Getenv(name + "_FILE")
		if os.Getenv(name) != "" || path == "" {
			continue
		}
		if err := createLocalSecret(path); err != nil {
			return fmt.Errorf("initialize %s secret file: %w", name, err)
		}
	}
	return nil
}

func createLocalSecret(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".key-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	random := make([]byte, 32)
	rand.Read(random)
	_, writeErr := temp.WriteString(hex.EncodeToString(random))
	if err := errors.Join(writeErr, temp.Sync(), temp.Close()); err != nil {
		return err
	}
	if err := os.Link(temp.Name(), path); !errors.Is(err, os.ErrExist) {
		return err
	}
	return nil
}
