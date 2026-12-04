package notifications

import (
	"context"
	"database/sql"
	"strconv"
)

func QueueAppointmentEvent(ctx context.Context, tx *sql.Tx, patientID, eventID string, version int64, kind string) error {
	key := "appointment-event:" + kind + ":" + eventID + ":" + strconv.FormatInt(version, 10)
	_, err := tx.ExecContext(ctx, `INSERT INTO patient_sms_jobs(dedupe_key,patient_id,kind)
		VALUES($1,$2,$3) ON CONFLICT(dedupe_key) DO NOTHING`, key, patientID, kind)
	return err
}
