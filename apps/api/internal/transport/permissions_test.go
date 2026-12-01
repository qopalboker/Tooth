package transport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/identity"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestPatientPermissionsOnExistingConnections(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	var patientID string
	if err := db.QueryRowContext(ctx, `INSERT INTO patients (mobile, first_name, last_name)
		VALUES ('09000000019','Fixture','Patient') RETURNING id`).Scan(&patientID); err != nil {
		t.Fatal(err)
	}
	challenge, err := service.BeginLogin(ctx, "09000000019", "127.0.0.1", "permission-fixture-begin")
	if err != nil {
		t.Fatal(err)
	}
	login, err := service.VerifyLogin(ctx, challenge.ID, testOTPCode, "permission-fixture-verify")
	if err != nil {
		t.Fatal(err)
	}

	type frame struct {
		Owner  string
		Action identity.Capability
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session := identityCookie(r, patientCookie)
		if _, err := service.AuthorizePatient(r.Context(), session, patientID, identity.PatientReadSelf); err != nil {
			identityError(w, err)
			return
		}
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()
		for {
			var input frame
			if wsjson.Read(r.Context(), socket, &input) != nil {
				return
			}
			code := "allowed"
			if _, err := service.AuthorizePatient(r.Context(), session, input.Owner, input.Action); err != nil {
				code = err.Error()
			}
			if wsjson.Write(r.Context(), socket, code) != nil {
				return
			}
		}
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	headers := http.Header{"Cookie": {patientCookie + "=" + login.Session}, "Origin": {server.URL}}
	socket, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		t.Fatal(err)
	}
	defer socket.CloseNow()
	verify := func(input frame, expected string) {
		t.Helper()
		if err := wsjson.Write(ctx, socket, input); err != nil {
			t.Fatal(err)
		}
		var result string
		if err := wsjson.Read(ctx, socket, &result); err != nil {
			t.Fatal(err)
		}
		if result != expected {
			t.Fatalf("%v: want %q, got %q", input, expected, result)
		}
	}

	verify(frame{patientID, identity.MessageSend}, "allowed")
	verify(frame{"foreign-owner", identity.PatientReadSelf}, "not_found")
	if _, err := db.ExecContext(ctx, "UPDATE patients SET blocked=true WHERE id=$1", patientID); err != nil {
		t.Fatal(err)
	}
	for _, action := range []identity.Capability{identity.ConsultationCreate, identity.MessageSend, identity.BookingCreate} {
		verify(frame{patientID, action}, "account_blocked")
	}
	verify(frame{patientID, identity.PatientReadSelf}, "allowed")

	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin})
	c := identityTestClient{t, router, testPatientOrigin}
	response := c.do("GET", "/patient/me", "", "", map[string]string{"Cookie": fmt.Sprintf("%s=%s", patientCookie, login.Session)}, 200)
	me := readTestJSON[struct{ Capabilities []identity.Capability }](t, response)
	if len(me.Capabilities) != 1 || me.Capabilities[0] != identity.PatientReadSelf {
		t.Fatal("blocked account capabilities did not refresh")
	}
}
