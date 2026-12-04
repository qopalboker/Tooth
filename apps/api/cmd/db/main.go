package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"bita.invalid/clinic/api/internal/config"
	"bita.invalid/clinic/api/internal/database"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/platform"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

var errDevelopmentAccounts = errors.New("initialize synthetic staff and patient accounts")

const usage = "usage: bita-db {up|status|seed|prepare|staff-bootstrap|production-staff-bootstrap USERNAME}"

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	command := args[0]
	switch command {
	case "up", "status", "seed", "prepare", "staff-bootstrap":
		if len(args) != 1 {
			return errors.New(usage)
		}
	case "production-staff-bootstrap":
		if len(args) != 2 {
			return errors.New(usage)
		}
	default:
		return errors.New(usage)
	}
	environment := os.Getenv("BITA_ENV")
	if _, err := config.LoadDevelopmentProviders(environment); err != nil {
		return err
	}
	if (command == "seed" || command == "prepare") && (!developmentBuild || environment != "development") {
		return fmt.Errorf("fixture preparation requires a development build and BITA_ENV=development")
	}
	if command == "staff-bootstrap" && (!developmentBuild || environment != "development" && environment != "test") {
		return fmt.Errorf("synthetic staff bootstrap requires a development build and BITA_ENV=development or test")
	}
	if command == "production-staff-bootstrap" && (developmentBuild || environment != "production") {
		return fmt.Errorf("production staff bootstrap requires a release build and BITA_ENV=production")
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
			count, err := database.ApplyMigrations(ctx, services.DB)
			if err != nil {
				return err
			}
			fmt.Printf("applied %d migration(s)\n", count)
			if err := config.PrepareDevelopmentSecrets(); err != nil {
				return err
			}
		}
		if err := database.Seed(ctx, environment, services); err != nil {
			return err
		}
		return seedAccounts(ctx, environment, services.DB)
	}
	db, err := platform.OpenDatabase(os.Getenv("BITA_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	if command == "staff-bootstrap" {
		if err := identity.BootstrapStaff(ctx, db, os.Getenv("BITA_BOOTSTRAP_STAFF_USERNAME"), os.Getenv("BITA_BOOTSTRAP_STAFF_PASSWORD")); err != nil {
			return fmt.Errorf("initialize first staff account: %w", err)
		}
		fmt.Println("initial staff account created")
		return nil
	}
	if command == "production-staff-bootstrap" {
		if err := database.CheckSchema(ctx, db); err != nil {
			return err
		}
		// Read one bounded line through stdin. Keep credentials out of argv and the container environment.
		password, err := bufio.NewReader(io.LimitReader(os.Stdin, 258)).ReadString('\n')
		password = strings.TrimSuffix(password, "\n")
		if err != nil && err != io.EOF || len(password) < 24 || len(password) > 256 {
			return fmt.Errorf("provide a random temporary password of 24–256 bytes through stdin")
		}
		if err := identity.BootstrapProductionStaff(ctx, db, args[1], password); err != nil {
			if errors.Is(err, identity.ErrStaffConflict) {
				return fmt.Errorf("staff bootstrap has already been used")
			}
			if errors.Is(err, identity.ErrInvalid) {
				return fmt.Errorf("invalid staff bootstrap username or password")
			}
			return fmt.Errorf("initialize first production staff account")
		}
		fmt.Println("initial production staff account created; password change is required")
		return nil
	}
	if command == "up" {
		count, err := database.ApplyMigrations(ctx, db)
		if err != nil {
			return err
		}
		fmt.Printf("applied %d migration(s)\n", count)
		return seedAccounts(ctx, environment, db)
	}
	migrator, err := database.Migrator(db)
	if err != nil {
		return fmt.Errorf("initialize migration provider")
	}
	version, err := migrator.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("read migration version")
	}
	fmt.Printf("schema version: %d\n", version)
	return nil
}
