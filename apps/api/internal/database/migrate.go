package database

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var migrations embed.FS

func ApplyMigrations(ctx context.Context, db *sql.DB) (int, error) {
	migrator, err := Migrator(db)
	if err != nil {
		return 0, fmt.Errorf("initialize migration provider")
	}
	result, err := migrator.Up(ctx)
	if err != nil {
		var failure *goose.PartialError
		if errors.As(err, &failure) {
			// Do not log PostgreSQL detail fields, which can include row data.
			return 0, fmt.Errorf("migration %d failed (%d applied)", failure.Failed.Source.Version, len(failure.Applied))
		}
		return 0, fmt.Errorf("apply migrations: check database connection and migration history")
	}
	return len(result), nil
}

// CheckSchema guards container restarts, where Compose does not wait on depends_on.
func CheckSchema(ctx context.Context, db *sql.DB) error {
	migrator, err := Migrator(db)
	if err != nil {
		return fmt.Errorf("initialize migration provider")
	}
	pending, err := migrator.HasPending(ctx)
	if err != nil || pending {
		return fmt.Errorf("database migrations are not ready")
	}
	return nil
}

func CheckReleaseIdentity(ctx context.Context, db *sql.DB) error {
	var developmentAccounts bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM staff_accounts WHERE development_fixture)`).Scan(&developmentAccounts)
	if err != nil {
		return fmt.Errorf("check release identity requires a migrated database")
	}
	if developmentAccounts {
		return fmt.Errorf("release startup refused a database with development staff accounts")
	}
	return nil
}

func Migrator(db *sql.DB) (*goose.Provider, error) {
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return nil, err
	}
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(goose.DialectPostgres, db, files, goose.WithSessionLocker(locker))
}
