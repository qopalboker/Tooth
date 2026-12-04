//go:build !foundationdev

package main

import (
	"context"
	"database/sql"
)

func seedAccounts(context.Context, string, *sql.DB) error { return nil }

const developmentBuild = false
