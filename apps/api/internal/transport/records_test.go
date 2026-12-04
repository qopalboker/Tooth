package transport

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/identity"
)

func TestPatientAccountStateAndAudit(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := context.Background()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	const password = "staff-fixture-only"
	if err := identity.BootstrapStaff(ctx, db, "fixture-admin", password); err != nil {
		t.Fatal(err)
	}
	admin, adminSession, err := service.StaffLogin(ctx, "fixture-admin", password, "", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	sessions := map[identity.Role]string{identity.Superadmin: adminSession}
	for _, role := range []identity.Role{identity.Doctor, identity.Assistant, identity.Secretary} {
		username := "test-" + string(role)
		if _, err := createActiveStaffFixture(ctx, db, service, adminSession, identity.StaffAccountInput{Username: username, Password: password, Role: role}); err != nil {
			t.Fatal(err)
		}
		_, session, err := service.StaffLogin(ctx, username, password, "", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		sessions[role] = session
	}
	var id string
	if err := db.QueryRowContext(ctx, `INSERT INTO patients (mobile,first_name,last_name)
		VALUES ('09000000071','Record','Fixture') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	base := "/staff/patients/" + id
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin})
	c := identityTestClient{t, router, testStaffOrigin}
	headers := func(role identity.Role) map[string]string {
		return map[string]string{
			"Cookie": staffCookie + "=" + sessions[role], "X-CSRF-Token": service.CSRF("staff", sessions[role]),
		}
	}
	c.do("GET", base, "", "", headers(identity.Superadmin), 200)
	c.do("GET", base, "", "", headers(identity.Secretary), 403)
	c.do("GET", base+"/timeline", "", "", headers(identity.Assistant), 403)
	limited := c.do("GET", base+"/account-state", "", "", headers(identity.Secretary), 200)
	if strings.Contains(limited.Body.String(), "first_name") || strings.Contains(limited.Body.String(), "mobile") {
		t.Fatal("limited projection included identity data")
	}
	c.do("PUT", base+"/block-state", `{"blocked":true,"version":1}`, "record-cross-csrf", map[string]string{"Cookie": staffCookie + "=" + adminSession}, 403)

	for at, role := range []identity.Role{identity.Assistant, identity.Secretary, identity.Doctor, identity.Superadmin} {
		body := fmt.Sprintf(`{"blocked":%t,"version":%d}`, at%2 == 0, at+1)
		key := "patient-state-fixture-" + string(role)
		first := readTestJSON[identity.AccountState](t, c.do("PUT", base+"/block-state", body, key, headers(role), 200))
		retry := readTestJSON[identity.AccountState](t, c.do("PUT", base+"/block-state", body, key, headers(role), 200))
		if first != retry || first.Blocked != (at%2 == 0) || first.Version != int64(at+2) {
			t.Fatalf("state mismatch: %+v %+v", first, retry)
		}
		c.do("PUT", base+"/block-state", body, key+"-stale", headers(role), 409)
	}

	result := readTestJSON[struct{ Items []identity.ActivityItem }](t, c.do("GET", base+"/timeline", "", "", headers(identity.Doctor), 200))
	if len(result.Items) != 1 {
		t.Fatalf("account status changes leaked into timeline: %v", result.Items)
	}
	entry := result.Items[0]
	_, offset := entry.OccurredAt.Zone()
	if entry.ActorID != admin.ID || entry.ActorRole != identity.Superadmin || entry.Action != "record_viewed" || offset != 12600 {
		t.Fatalf("unexpected staff audit entry: %+v", entry)
	}
	c.do("GET", base+"/timeline?section=conversation", "", "", headers(identity.Superadmin), 403)
	c.do("GET", base+"/timeline?before=0", "", "", headers(identity.Doctor), 422)
	if _, err := db.ExecContext(ctx, `INSERT INTO patient_staff_activity(patient_id,actor_id,actor_role,section,action)
		SELECT $1,$2,'superadmin','conversation','conversation_closed' FROM generate_series(1,51)`, id, admin.ID); err != nil {
		t.Fatal(err)
	}
	first := readTestJSON[identity.ActivityPage](t, c.do("GET", base+"/timeline?section=conversation", "", "", headers(identity.Doctor), 200))
	if len(first.Items) != 50 || first.NextBefore == "" {
		t.Fatal("expected a full page of conversation activity with a cursor")
	}
	last := readTestJSON[identity.ActivityPage](t, c.do("GET", base+"/timeline?section=conversation&before="+first.NextBefore, "", "", headers(identity.Doctor), 200))
	if len(last.Items) != 1 || last.Items[0].ID >= first.Items[49].ID || last.NextBefore != "" {
		t.Fatal("activity page repeated an event or did not respect the section")
	}
	for table, query := range map[string]string{
		"timeline": "SELECT count(*) FROM patient_staff_activity WHERE action LIKE '%block%'",
		"security": "SELECT count(*) FROM staff_security_events WHERE action LIKE '%block%'",
	} {
		var count int
		if err := db.QueryRowContext(ctx, query).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s recorded block/unblock: %d %v", table, count, err)
		}
	}
}
