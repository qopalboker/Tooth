package booking

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"bita.invalid/clinic/api/internal/identity"
	"github.com/jackc/pgx/v5/pgconn"
)

type Bank struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version int64  `json:"version"`
}

type BankChange struct {
	Name    string `json:"name,omitempty"`
	Version int64  `json:"version,omitempty"`
}

func (s *Service) Banks(ctx context.Context, session string) ([]Bank, error) {
	if _, err := s.identity.AuthorizeStaff(ctx, session, identity.BankManage); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,version FROM bank_directory WHERE NOT archived ORDER BY name,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Bank{}
	for rows.Next() {
		var bank Bank
		if err := rows.Scan(&bank.ID, &bank.Name, &bank.Version); err != nil {
			return nil, err
		}
		items = append(items, bank)
	}
	return items, rows.Err()
}

func (s *Service) ChangeBank(ctx context.Context, session, method, id, key string, change BankChange) (Bank, error) {
	change.Name = strings.TrimSpace(change.Name)
	if id != "" && (!identity.ValidID(id) || change.Version < 1) ||
		id == "" && change.Version != 0 ||
		method != "DELETE" && (change.Name == "" || utf8.RuneCountInString(change.Name) > 120 || strings.ContainsAny(change.Name, "\x00\r\n")) {
		return Bank{}, identity.ErrInvalid
	}
	payload, err := json.Marshal(struct {
		Method string
		ID     string
		BankChange
	}{method, id, change})
	if err != nil {
		return Bank{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Bank{}, err
	}
	defer tx.Rollback()
	actor, err := s.identity.LockStaffSession(ctx, tx, session, identity.BankManage)
	if err != nil {
		return Bank{}, err
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('bank-directory',0))`); err != nil {
		return Bank{}, err
	}
	var saved Bank
	var replay []byte
	var matches bool
	err = tx.QueryRowContext(ctx, `SELECT result,payload=$3::jsonb FROM bank_directory_operations
		WHERE actor_id=$1 AND request_key=$2`, actor.ID, key, string(payload)).Scan(&replay, &matches)
	if err == nil {
		if !matches {
			return Bank{}, identity.ErrConflict
		}
		err = json.Unmarshal(replay, &saved)
		return saved, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Bank{}, err
	}

	var row *sql.Row
	switch method {
	case "POST":
		row = tx.QueryRowContext(ctx, `INSERT INTO bank_directory(name) VALUES($1) RETURNING id,name,version`, change.Name)
	case "PATCH":
		row = tx.QueryRowContext(ctx, `UPDATE bank_directory SET name=$3,version=version+1
			WHERE id=$1 AND version=$2 AND NOT archived RETURNING id,name,version`, id, change.Version, change.Name)
	case "DELETE":
		row = tx.QueryRowContext(ctx, `UPDATE bank_directory SET archived=true,version=version+1
			WHERE id=$1 AND version=$2 AND NOT archived RETURNING id,name,version`, id, change.Version)
	default:
		return Bank{}, identity.ErrInvalid
	}
	if err := row.Scan(&saved.ID, &saved.Name, &saved.Version); err != nil {
		var pgErr *pgconn.PgError
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return Bank{}, identity.ErrStaleVersion
		case errors.As(err, &pgErr) && pgErr.Code == "23505":
			return Bank{}, identity.ErrConflict
		default:
			return Bank{}, err
		}
	}
	result, err := json.Marshal(saved)
	if err != nil {
		return Bank{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO bank_directory_operations(actor_id,request_key,payload,result)
		VALUES($1,$2,$3::jsonb,$4::jsonb)`, actor.ID, key, string(payload), string(result)); err != nil {
		return Bank{}, err
	}
	return saved, tx.Commit()
}
