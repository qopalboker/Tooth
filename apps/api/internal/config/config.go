package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"time"
)

type Component string

const (
	API    Component = "api"
	Worker Component = "worker"
)

type Config struct {
	Environment     string
	Address         string
	ShutdownTimeout time.Duration
}

func Load(component Component) (Config, error) {
	return load(component, os.Getenv)
}

func load(component Component, lookup func(string) string) (Config, error) {
	environment := fallback(lookup("BITA_ENV"), "development")
	switch environment {
	case "development", "test", "staging", "production":
	default:
		return Config{}, fmt.Errorf("BITA_ENV must be development, test, staging, or production")
	}

	if _, err := loadDevelopmentProviders(environment, lookup); err != nil {
		return Config{}, err
	}

	var key, defaultAddress string
	switch component {
	case API:
		key, defaultAddress = "BITA_API_ADDR", "127.0.0.1:8080"
	case Worker:
		key, defaultAddress = "BITA_WORKER_ADDR", "127.0.0.1:8081"
	default:
		return Config{}, fmt.Errorf("unknown component")
	}
	address := fallback(lookup(key), defaultAddress)
	_, port, err := net.SplitHostPort(address)
	number, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || number < 1 || number > 65535 {
		return Config{}, fmt.Errorf("%s must be a host:port address", key)
	}

	shutdown, err := time.ParseDuration(fallback(lookup("BITA_SHUTDOWN_TIMEOUT"), "10s"))
	if err != nil || shutdown <= 0 {
		return Config{}, fmt.Errorf("BITA_SHUTDOWN_TIMEOUT must be a positive duration")
	}
	return Config{Environment: environment, Address: address, ShutdownTimeout: shutdown}, nil
}

func fallback(value, defaultValue string) string {
	if value == "" {
		return defaultValue
	}
	return value
}
