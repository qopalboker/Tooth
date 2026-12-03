package booking

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"bita.invalid/clinic/api/internal/identity"
	"github.com/jackc/pgx/v5/pgconn"
)

const refundStatusSQL = `CASE WHEN f.refunded_at IS NOT NULL THEN 'completed'
	WHEN f.approved_at IS NOT NULL THEN 'approved_awaiting_manual_record' ELSE f.review_status END`

type Refund struct {
	ID         string     `json:"id"`
	Status     string     `json:"status"`
	RefundedAt *time.Time `json:"refunded_at,omitempty"`
	Version    int64      `json:"version"`
	Reason     string     `json:"reason,omitempty"`
	CanReject  bool       `json:"can_reject,omitempty"`
}

type PaymentReview struct {
	ID              string  `json:"payment_attempt_id"`
	RequestID       string  `json:"appointment_request_id"`
	PatientName     string  `json:"patient_name"`
	Provider        string  `json:"provider"`
	ProviderID      string  `json:"provider_id,omitempty"`
	BankReference   string  `json:"bank_reference,omitempty"`
	AmountToman     int     `json:"amount_toman"`
	SandboxVerified bool    `json:"sandbox_verified,omitempty"`
	Refund          *Refund `json:"refund,omitempty"`
}

type PaymentReviewPage struct {
	Items      []PaymentReview `json:"items"`
	NextBefore string          `json:"next_before,omitempty"`
}

func (s *Checkout) StaffPaymentReviews(ctx context.Context, session, before string) (PaymentReviewPage, error) {
	if _, err := s.identity.AuthorizeStaff(ctx, session, identity.AppointmentManage); err != nil {
		return PaymentReviewPage{}, err
	}
	if before != "" && !identity.ValidID(before) {
		return PaymentReviewPage{}, identity.ErrInvalid
	}
	const pageSize = 30
	rows, err := s.db.QueryContext(ctx, `SELECT p.id,p.appointment_request_id,
		concat_ws(' ',u.first_name,u.last_name),p.provider,COALESCE(p.provider_id,''),COALESCE(p.bank_reference,''),
		p.amount_toman,p.sandbox_verified,f.id,CASE WHEN f.id IS NOT NULL THEN `+refundStatusSQL+` END,f.refunded_at,COALESCE(f.review_version,0),COALESCE(f.decision_reason,''),COALESCE(f.reason<>'unallocated_payment',false)
		FROM payment_attempts p JOIN appointment_requests r ON r.id=p.appointment_request_id
		JOIN booking_attempts b ON b.id=r.booking_attempt_id JOIN patients u ON u.id=b.patient_id
		LEFT JOIN refund_requests f ON f.payment_attempt_id=p.id
		WHERE (p.status IN ('unresolved','creation_unknown','needs_refund') OR f.id IS NOT NULL
			OR p.status='creating' AND p.created_at <= clock_timestamp()-interval '20 seconds'
			OR p.status='started' AND LEAST(p.redirected_at+interval '10 minutes',r.hold_expires_at)<=clock_timestamp())
		AND (NULLIF($1,'') IS NULL OR (p.created_at,p.id) <
			(SELECT created_at,id FROM payment_attempts WHERE id=NULLIF($1,'')::uuid))
		ORDER BY p.created_at DESC,p.id DESC LIMIT $2`, before, pageSize+1)
	if err != nil {
		return PaymentReviewPage{}, err
	}
	defer rows.Close()
	page := PaymentReviewPage{Items: []PaymentReview{}}
	for rows.Next() {
		var item PaymentReview
		var refundID, status *string
		var refund Refund
		err := rows.Scan(&item.ID, &item.RequestID, &item.PatientName, &item.Provider, &item.ProviderID,
			&item.BankReference, &item.AmountToman, &item.SandboxVerified, &refundID, &status, &refund.RefundedAt, &refund.Version, &refund.Reason, &refund.CanReject)
		if err != nil {
			return PaymentReviewPage{}, err
		}
		if refundID != nil {
			refund.ID, refund.Status = *refundID, *status
			item.Refund = &refund
		}
		if len(page.Items) == pageSize {
			page.NextBefore = page.Items[pageSize-1].ID
			break
		}
		page.Items = append(page.Items, item)
	}
	return page, rows.Err()
}

type ManualRefund struct {
	Date    string `json:"date"`
	Time    string `json:"time"`
	Comment string `json:"comment"`
}

func (s *Checkout) ApproveRefund(ctx context.Context, session, id, key string) (Refund, error) {
	return s.changeRefund(ctx, session, id, key, nil, "")
}

func (s *Checkout) RecordRefund(ctx context.Context, session, id, key string, input ManualRefund) (Refund, error) {
	tehran, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		return Refund{}, err
	}
	const layout = "2006-01-02T15:04"
	value := input.Date + "T" + input.Time
	occurred, err := time.ParseInLocation(layout, value, tehran)
	comment := strings.TrimSpace(input.Comment)
	if err != nil || occurred.Format(layout) != value || utf8.RuneCountInString(comment) > 500 {
		return Refund{}, identity.ErrInvalid
	}
	return s.changeRefund(ctx, session, id, key, &occurred, comment)
}

func (s *Checkout) changeRefund(ctx context.Context, session, id, key string, occurred *time.Time, comment string) (Refund, error) {
	if !identity.ValidID(id) {
		return Refund{}, identity.ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Refund{}, err
	}
	defer tx.Rollback()
	actor, err := s.identity.LockStaffSession(ctx, tx, session, identity.AppointmentManage)
	if err != nil {
		return Refund{}, err
	}
	current, savedComment, err := readRefund(ctx, tx, id)
	if err != nil {
		return Refund{}, err
	}

	action, expected := "approved", "pending_review"
	if occurred != nil {
		action, expected = "manual_completion", "approved_awaiting_manual_record"
	}
	var savedActor, savedKey string
	err = tx.QueryRowContext(ctx, `SELECT actor_id,request_key FROM refund_request_actions
		WHERE refund_request_id=$1 AND action=$2`, id, action).Scan(&savedActor, &savedKey)
	if err == nil {
		if savedActor != actor.ID || savedKey != key ||
			(occurred != nil && (current.RefundedAt == nil || !current.RefundedAt.Equal(*occurred) || savedComment != comment)) {
			return Refund{}, identity.ErrConflict
		}
		return current, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Refund{}, err
	}
	if current.Status != expected && (occurred != nil || current.Status != "waiting_unblock" && current.Status != "needs_alternative") {
		return Refund{}, identity.ErrConflict
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO refund_request_actions(refund_request_id,action,actor_id,actor_role,request_key)
		VALUES($1,$2,$3,$4,$5)`, id, action, actor.ID, actor.Role, key)
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return Refund{}, identity.ErrConflict
		}
		return Refund{}, err
	}
	if occurred == nil {
		_, err = tx.ExecContext(ctx, `UPDATE refund_requests SET approved_at=clock_timestamp(),review_status='pending_review',decision_reason=NULL,review_version=review_version+1 WHERE id=$1`, id)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE refund_requests SET refunded_at=$2,comment=NULLIF($3,''),review_version=review_version+1 WHERE id=$1`, id, occurred, comment)
	}
	if err != nil {
		return Refund{}, err
	}
	current, _, err = readRefund(ctx, tx, id)
	if err != nil {
		return Refund{}, err
	}
	return current, tx.Commit()
}

func readRefund(ctx context.Context, tx *sql.Tx, id string) (Refund, string, error) {
	var current Refund
	var comment string
	err := tx.QueryRowContext(ctx, `SELECT id,`+refundStatusSQL+`,refunded_at,COALESCE(comment,''),review_version,COALESCE(decision_reason,''),reason<>'unallocated_payment'
		FROM refund_requests f WHERE id=$1 FOR UPDATE`, id).
		Scan(&current.ID, &current.Status, &current.RefundedAt, &comment, &current.Version, &current.Reason, &current.CanReject)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return current, comment, err
}
