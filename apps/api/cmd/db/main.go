package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"bita.invalid/clinic/api/internal/database"
	"bita.invalid/clinic/api/internal/platform"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: bita-db {up|status|seed|prepare}")
	}
	command := args[0]
	switch command {
	case "up", "status", "seed", "prepare":
	default:
		return fmt.Errorf("usage: bita-db {up|status|seed|prepare}")
	}
	environment := os.Getenv("BITA_ENV")
	if (command == "seed" || command == "prepare") && environment != "development" {
		return fmt.Errorf("fixture seed requires BITA_ENV=development")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if command == "seed" || command == "prepare" {
		settings, enabled, err := platform.Load(environment)
		if err != nil {
			return err
		}
		if !enabled {
			return fmt.Errorf("fixture seed requires configured services")
		}
		services, err := platform.Open(settings)
		if err != nil {
			return err
		}
		defer services.Close()
		if command == "prepare" {
			migrator, err := database.Migrator(services.DB)
			if err != nil {
				return fmt.Errorf("initialize migration provider")
			}
			if _, err := migrator.Up(ctx); err != nil {
				return fmt.Errorf("apply migrations")
			}
		}
		return database.Seed(ctx, environment, services)
	}
	db, err := platform.OpenDatabase(os.Getenv("BITA_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	migrator, err := database.Migrator(db)
	if err != nil {
		return fmt.Errorf("initialize migration provider")
	}
	if command == "up" {
		result, err := migrator.Up(ctx)
		if err != nil {
			return fmt.Errorf("apply migrations")
		}
		fmt.Printf("applied %d migration(s)\n", len(result))
		return nil
	}
	version, err := migrator.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("read migration version")
	}
	fmt.Printf("schema version: %d\n", version)
	return nil
}
