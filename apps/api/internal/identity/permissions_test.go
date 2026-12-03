package identity

import (
	"errors"
	"testing"
)

func TestStaffPermissionMatrix(t *testing.T) {
	checks := []struct {
		right Capability
		roles []Role
	}{
		{PatientReadBase, []Role{Doctor, Superadmin}},
		{ConversationRead, []Role{Doctor, Assistant, Secretary}},
		{MessageSend, []Role{Doctor, Assistant, Secretary}},
		{ConversationAssign, []Role{Doctor, Assistant, Secretary, Superadmin}},
		{PatientBlock, []Role{Doctor, Assistant, Secretary, Superadmin}},
		{VisitMark, []Role{Doctor, Assistant, Secretary}},
		{NoteRead, []Role{Doctor, Assistant, Secretary, Superadmin}},
		{NoteCreate, []Role{Doctor, Assistant, Secretary, Superadmin}},
		{NoteManage, []Role{Superadmin}},
		{StaffManage, []Role{Superadmin}},
		{CalendarManage, []Role{Superadmin}},
		{BankManage, []Role{Superadmin}},
		{PaymentSettingsManage, []Role{Superadmin}},
		{RequestManage, []Role{Doctor}},
		{AppointmentManage, []Role{Doctor, Assistant, Secretary, Superadmin}},
		{"attachment.read.unrestricted", nil},
		{"conversation.read.unrestricted", nil},
	}
	for _, role := range []Role{Doctor, Assistant, Secretary, Superadmin, "unknown"} {
		for _, c := range checks {
			allowed := false
			for _, r := range c.roles {
				allowed = allowed || r == role
			}
			member := Staff{Role: role, Enabled: true}
			if member.Allows(c.right) != allowed {
				t.Errorf("%s %s: expected allowed=%t", role, c.right, allowed)
			}
			if (Staff{Role: role}).Allows(c.right) {
				t.Errorf("disabled %s received %s", role, c.right)
			}
		}
	}
	assistant := Staff{Role: Assistant, Enabled: true}
	if assistant.CanManageRefund(false) || !assistant.CanManageRefund(true) {
		t.Fatal("refund access must follow explicit request management permission")
	}
}

func TestPatientOwnershipAndState(t *testing.T) {
	for _, capability := range []Capability{PatientUpdateSelf, ConsultationCreate, MessageSend, BookingCreate} {
		active := Patient{ID: "owner"}
		if err := active.Authorize(active.ID, capability); err != nil {
			t.Error(err)
		}
		if err := active.Authorize("different", capability); !errors.Is(err, ErrNotFound) {
			t.Errorf("unexpected foreign access: %v", err)
		}
		active.Blocked = true
		if err := active.Authorize(active.ID, capability); !errors.Is(err, ErrAccountBlocked) {
			t.Errorf("unexpected blocked access: %v", err)
		}
		if err := active.Authorize(active.ID, PatientReadSelf); err != nil {
			t.Error(err)
		}
	}
}
