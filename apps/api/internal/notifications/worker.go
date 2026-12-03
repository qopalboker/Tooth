package notifications

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"
)

type EventSender interface {
	SendEvent(ctx context.Context, localID int64, mobile, body string) (time.Time, error)
}

type Worker struct {
	db     *sql.DB
	sender EventSender
}

func NewWorker(db *sql.DB, sender EventSender) *Worker {
	return &Worker{db: db, sender: sender}
}

// ProcessNext dispatches one due job. Patient mutations and dispatch use the
// same patient row lock, so a committed read or appointment change wins over
// a send that has not started yet. Other workers can process other patients.
func (w *Worker) ProcessNext(ctx context.Context, now time.Time) (bool, error) {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var patientID, mobile, locale string
	err = tx.QueryRowContext(ctx, `SELECT p.id,p.mobile,p.locale
		FROM patient_sms_jobs j JOIN patients p ON p.id=j.patient_id
		WHERE j.state='pending' AND COALESCE(j.retry_at,j.due_at)<=$1
		ORDER BY COALESCE(j.retry_at,j.due_at),j.id LIMIT 1 FOR UPDATE OF p SKIP LOCKED`, now).
		Scan(&patientID, &mobile, &locale)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	var id int64
	var kind string
	var period sql.NullString
	var eligible bool
	var attempts int
	// Read again after the lock, including the current domain state.
	err = tx.QueryRowContext(ctx, `SELECT j.id,j.kind,j.unread_period_id,j.attempts,
		CASE WHEN j.unread_period_id IS NOT NULL THEN
			u.closed_at IS NULL AND c.last_staff_seq>c.patient_read_seq
		WHEN j.appointment_id IS NOT NULL THEN
			a.status='confirmed' AND a.starts_at=j.visit_starts_at AND a.starts_at>$2
		ELSE true END
		FROM patient_sms_jobs j
		LEFT JOIN sms_unread_periods u ON u.id=j.unread_period_id
		LEFT JOIN conversations c ON c.id=u.conversation_id
		LEFT JOIN calendar_claims a ON a.id=j.appointment_id
		WHERE j.patient_id=$1 AND j.state='pending' AND COALESCE(j.retry_at,j.due_at)<=$2
		ORDER BY COALESCE(j.retry_at,j.due_at),j.id LIMIT 1 FOR UPDATE OF j`, patientID, now).
		Scan(&id, &kind, &period, &attempts, &eligible)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !eligible {
		_, err := tx.ExecContext(ctx, `UPDATE patient_sms_jobs SET state='cancelled' WHERE id=$1`, id)
		if err != nil {
			return false, err
		}
		return true, tx.Commit()
	}

	body, err := messageText(kind, locale)
	if err != nil {
		return false, err
	}
	acceptedAt, sendErr := w.sender.SendEvent(ctx, id, mobile, body)
	if sendErr != nil {
		retryAt := now.Add(time.Minute << attempts)
		_, err = tx.ExecContext(ctx, `UPDATE patient_sms_jobs SET attempts=attempts+1,retry_at=$2,
			state=CASE WHEN attempts+1>=5 THEN 'failed' ELSE state END WHERE id=$1`, id, retryAt)
		if err != nil {
			return false, err
		}
		if err := tx.Commit(); err != nil {
			return false, err
		}
		return true, errSendEvent
	}
	_, err = tx.ExecContext(ctx, `UPDATE patient_sms_jobs SET state='accepted',accepted_at=$2,
		attempts=attempts+1,retry_at=NULL WHERE id=$1`, id, acceptedAt)
	if err != nil {
		return false, err
	}
	if kind == "chat_unread_first" {
		_, err = tx.ExecContext(ctx, `INSERT INTO patient_sms_jobs(dedupe_key,patient_id,kind,unread_period_id,due_at)
			VALUES('chat-second:'||$2::uuid,$1,'chat_unread_second',$2,$3)
			ON CONFLICT(unread_period_id,kind) DO NOTHING`, patientID, period, acceptedAt.Add(time.Hour))
		if err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

var errSendEvent = errors.New("patient SMS provider rejected the request or did not confirm acceptance")

func (w *Worker) Run(ctx context.Context, logger *slog.Logger) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		for range 20 {
			processed, err := w.ProcessNext(ctx, time.Now())
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				if errors.Is(err, errSendEvent) {
					logger.Warn("patient SMS provider call failed")
				} else {
					logger.Error("patient SMS job processing failed")
				}
			}
			if !processed {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
