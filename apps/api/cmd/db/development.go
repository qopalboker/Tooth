//go:build foundationdev

package main

import (
	"context"
	"database/sql"

	"bita.invalid/clinic/api/internal/identity"
)

func seedAccounts(ctx context.Context, environment string, db *sql.DB) error {
	if environment != "development" && environment != "test" {
		return nil
	}
	if err := identity.SeedDevelopmentAccounts(ctx, environment, db); err != nil {
		return errDevelopmentAccounts
	}
	return nil
}

const developmentBuild = true
