package transport

import (
	"context"
	"fmt"
	"net/url"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/identity"
)

func TestStaffDirectoryScopesAndPagination(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := context.Background()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	const password = "staff-fixture-only"
	if err := identity.BootstrapStaff(ctx, db, "fixture-admin", password); err != nil {
		t.Fatal(err)
	}
	_, adminSession, err := service.StaffLogin(ctx, "fixture-admin", password, "", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	roles := map[identity.Role]string{identity.Superadmin: adminSession}
	for _, role := range []identity.Role{identity.Doctor, identity.Assistant, identity.Secretary} {
		username := "test-" + string(role)
		if _, err := createActiveStaffFixture(ctx, db, service, adminSession, identity.StaffAccountInput{Username: username, Password: password, Role: role}); err != nil {
			t.Fatal(err)
		}
		_, session, err := service.StaffLogin(ctx, username, password, "", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		roles[role] = session
	}
	var recordID string
	if err := db.QueryRowContext(ctx, `INSERT INTO patients (mobile,first_name,last_name)
		VALUES ('09000000061','آزمایشی','نخست') RETURNING id`).Scan(&recordID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO patients (mobile,first_name,last_name)
		VALUES ('09000000062','آزمایشی','دوم'),('09000000063','دیگر','نفر')`); err != nil {
		t.Fatal(err)
	}
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin})
	c := identityTestClient{t, router, testStaffOrigin}
	headers := func(role identity.Role) map[string]string {
		return map[string]string{"Cookie": fmt.Sprintf("%s=%s", staffCookie, roles[role])}
	}
	c.do("GET", "/staff/patients", "", "", nil, 401)
	for _, role := range []identity.Role{identity.Assistant, identity.Secretary} {
		c.do("GET", "/staff/patients", "", "", headers(role), 403)
		c.do("GET", "/staff/patients/"+recordID, "", "", headers(role), 403)
	}
	query := "/staff/patients?limit=1&q=" + url.QueryEscape("آزمایشی")
	first := readTestJSON[identity.PatientDirectoryPage](t, c.do("GET", query, "", "", headers(identity.Doctor), 200))
	if len(first.Items) != 1 || first.NextCursor == "" {
		t.Fatalf("first page: %+v", first)
	}
	second := readTestJSON[identity.PatientDirectoryPage](t, c.do("GET", query+"&cursor="+url.QueryEscape(first.NextCursor), "", "", headers(identity.Doctor), 200))
	if len(second.Items) != 1 || second.Items[0].ID == first.Items[0].ID || second.NextCursor != "" {
		t.Fatalf("second page: %+v", second)
	}
	c.do("GET", query+"&cursor="+url.QueryEscape(first.NextCursor), "", "", headers(identity.Superadmin), 422)
	c.do("GET", "/staff/patients?cursor="+url.QueryEscape(first.NextCursor), "", "", headers(identity.Doctor), 422)
	phone := readTestJSON[identity.PatientDirectoryPage](t, c.do("GET", "/staff/patients?q="+url.QueryEscape("+۹۸۹۰۰۰۰۰۰۰۶۱"), "", "", headers(identity.Superadmin), 200))
	if len(phone.Items) != 1 || phone.Items[0].ID != recordID {
		t.Fatalf("phone search: %+v", phone)
	}
	c.do("GET", "/staff/patients/"+recordID, "", "", headers(identity.Superadmin), 200)
}
