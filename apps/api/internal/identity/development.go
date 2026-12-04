//go:build foundationdev

package identity

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const developmentPatientID = "ddd00000-0000-4000-8000-000000000001"
const DevelopmentPatientMobile = "09000000000"
const developmentAdminID = "ddd00000-0000-4000-8000-000000000002"
const developmentDoctorID = "ddd00000-0000-4000-8000-000000000003"

func DevelopmentStaffAccounts() []DevelopmentStaffAccount {
	return []DevelopmentStaffAccount{
		{Username: "admin", Password: "123456789", Role: Superadmin, ID: developmentAdminID},
		{Username: "demo-doctor", Password: "bita-demo-doctor", Role: Doctor, ID: developmentDoctorID},
		{Username: "demo-assistant", Password: "bita-demo-assistant", Role: Assistant, ID: "ddd00000-0000-4000-8000-000000000004"},
		{Username: "demo-secretary", Password: "bita-demo-secretary", Role: Secretary, ID: "ddd00000-0000-4000-8000-000000000005"},
	}
}

func SeedDevelopmentAccounts(ctx context.Context, environment string, db *sql.DB) error {
	if environment != "development" && environment != "test" {
		return ErrForbidden
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(734199611)`); err != nil {
		return err
	}
	for _, fixture := range DevelopmentStaffAccounts() {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM staff_accounts WHERE id=$1 OR username=$2)`,
			fixture.ID, fixture.Username).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		hash, err := encodePassword(ctx, fixture.Password)
		if err != nil {
			return err
		}
		specialty := ""
		if fixture.Role == Doctor {
			specialty = "Endodontics (demo)"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO staff_accounts
			(id,username,password_hash,role,password_change_required,development_fixture,first_name,last_name,display_name,contact_email,specialty)
			VALUES ($1,$2,$3,$4,$5,true,'Fixture','Staff',$6,$2||'@example.invalid',$7)
			ON CONFLICT DO NOTHING`, fixture.ID, fixture.Username, hash, fixture.Role, fixture.Role == Superadmin,
			"Demo "+string(fixture.Role), specialty); err != nil {
			return err
		}
	}
	var doctorExists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM staff_accounts WHERE id=$1 AND role='doctor')`,
		developmentDoctorID).Scan(&doctorExists); err != nil {
		return err
	}
	var created string
	err = tx.QueryRowContext(ctx, `INSERT INTO patients (id,mobile,first_name,last_name,has_booklet,notifications_enabled)
		VALUES ($1,$2,'Demo','Patient',true,false) ON CONFLICT DO NOTHING RETURNING id`,
		developmentPatientID, DevelopmentPatientMobile).Scan(&created)
	if err == sql.ErrNoRows || !doctorExists && err == nil {
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	var conversation string
	err = tx.QueryRowContext(ctx, `INSERT INTO conversations (patient_id,tooth_selection,tooth_ids,issue_type,
		title,description,consent_version,consent_locale,assignee_id,last_message_seq,last_staff_seq)
		VALUES ($1,'unknown','{}','tooth_pain','Demo consultation','Synthetic consultation for panel review.',
			'v1','en',$2,2,2) RETURNING id`, created, developmentDoctorID).Scan(&conversation)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO chat_messages (conversation_id,seq,sender_realm,sender_id,body)
		VALUES ($1,2,'staff',$2,'This is a demo reply from the clinic.')`, conversation, developmentDoctorID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO visit_eligibilities (conversation_id,patient_id,doctor_id,actor_id,actor_role,request_key,expected_version)
		VALUES ($1,$2,$3,$3,'doctor','development-fixture-visit',1)`, conversation, created, developmentDoctorID); err != nil {
		return err
	}
	// Give the demo patient bookable slots on a clean database. The shared
	// clinic schedule stays untouched once an operator has saved a revision.
	if _, err := tx.ExecContext(ctx, `INSERT INTO clinic_schedule_revisions
		(version,default_duration_minutes,weekly_rules,date_exceptions,actor_id,actor_role,occurred_at,request_key,payload_hash)
		SELECT 2,60,'[
			{"weekday":0,"windows":[{"start":"09:00","end":"13:00"}]},
			{"weekday":2,"windows":[{"start":"09:00","end":"13:00"}]},
			{"weekday":4,"windows":[{"start":"09:00","end":"13:00"}]}
		]','[]',id,'superadmin',now(),'development-fixture-schedule',sha256('development-fixture-schedule'::bytea)
		FROM staff_accounts WHERE id=$1 AND role='superadmin'
		AND NOT EXISTS (SELECT 1 FROM clinic_schedule_revisions WHERE version>1)
		ON CONFLICT DO NOTHING`, developmentAdminID); err != nil {
		return err
	}

	return tx.Commit()
}

type developmentSMS struct{ db *sql.DB }

func (sms developmentSMS) Send(ctx context.Context, mobile, _ string) error {
	return allowDevelopmentOTP(ctx, sms.db, mobile)
}

func allowDevelopmentOTP(ctx context.Context, db querier, mobile string) error {
	if mobile != DevelopmentPatientMobile {
		return ErrForbidden
	}
	// A lookalike number in a pre-existing database must never gain demo access.
	var seeded bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM patients WHERE id=$1 AND mobile=$2)`,
		developmentPatientID, mobile).Scan(&seeded)
	if err != nil {
		return err
	}
	if !seeded {
		return ErrForbidden
	}
	return nil
}

func NewWithDevelopmentSMS(db *sql.DB, cache *redis.Client, secret, code string, captcha Captcha) *Service {
	service := New(db, cache, secret, developmentSMS{db: db}, captcha)
	service.fixtureCode = code
	service.otpAllowed = allowDevelopmentOTP
	return service
}

type DevelopmentCaptcha struct {
	signer Service
}

func NewDevelopmentCaptcha(secret string) *DevelopmentCaptcha {
	return &DevelopmentCaptcha{signer: Service{secret: []byte(secret)}}
}

func (mock *DevelopmentCaptcha) Challenge() string {
	value := token() + "." + strconv.FormatInt(time.Now().Add(captchaTTL).Unix(), 10)
	return value + "." + mock.signer.digest("development-captcha", value)
}

func (mock *DevelopmentCaptcha) Verify(_ context.Context, challenge string) error {
	value, signature, _ := strings.Cut(challenge, ".")
	expiration, signature, _ := strings.Cut(signature, ".")
	expires, err := strconv.ParseInt(expiration, 10, 64)
	if !ValidToken(value) || err != nil || !time.Now().Before(time.Unix(expires, 0)) ||
		subtle.ConstantTimeCompare([]byte(signature), []byte(mock.signer.digest("development-captcha", value+"."+expiration))) != 1 {
		return ErrCaptcha
	}
	return nil
}
