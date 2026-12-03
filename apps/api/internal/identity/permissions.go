package identity

import (
	"context"
	"errors"
	"slices"
)

type Capability string

const (
	PatientReadSelf    Capability = "patient.read.self"
	PatientUpdateSelf  Capability = "patient.update.self"
	ConsultationCreate Capability = "consultation.create"
	MessageSend        Capability = "message.send"
	BookingCreate      Capability = "booking.create"

	AttachmentRead     Capability = "attachment.read"
	AttachmentUpload   Capability = "attachment.upload"
	ConversationRead   Capability = "conversation.read"
	ConversationClose  Capability = "conversation.close"
	ConversationAssign Capability = "conversation.assign"

	PatientReadBase       Capability = "patient.read.base"
	PatientBlock          Capability = "patient.block"
	VisitMark             Capability = "visit.mark"
	NoteRead              Capability = "note.read"
	NoteCreate            Capability = "note.create"
	NoteManage            Capability = "note.manage"
	StaffManage           Capability = "staff.manage"
	RequestManage         Capability = "request.manage"
	AppointmentManage     Capability = "appointment.manage"
	CalendarManage        Capability = "calendar.manage"
	BankManage            Capability = "bank.manage"
	PaymentSettingsManage Capability = "payment.settings.manage"
)

var ErrAccountBlocked = errors.New("account_blocked")

var staffPolicy = map[Role][]Capability{
	Doctor:     {AttachmentRead, AttachmentUpload, ConversationRead, ConversationClose, ConversationAssign, MessageSend, PatientReadBase, PatientBlock, VisitMark, NoteRead, NoteCreate, RequestManage, AppointmentManage},
	Assistant:  {ConversationRead, ConversationAssign, MessageSend, PatientBlock, VisitMark, NoteRead, NoteCreate, AppointmentManage},
	Secretary:  {ConversationRead, ConversationAssign, MessageSend, PatientBlock, VisitMark, NoteRead, NoteCreate, AppointmentManage},
	Superadmin: {ConversationAssign, PatientReadBase, PatientBlock, NoteRead, NoteCreate, NoteManage, StaffManage, CalendarManage, BankManage, AppointmentManage, PaymentSettingsManage},
}

func (account Staff) Capabilities() []Capability {
	if !account.Enabled {
		return []Capability{}
	}
	return slices.Clone(staffPolicy[account.Role])
}

func (account Staff) Allows(capability Capability) bool {
	return account.Enabled && slices.Contains(staffPolicy[account.Role], capability)
}

// Request management may be granted by the request module after it has
// checked the actor's explicit permission for the specific request.
func (account Staff) CanManageRefund(hasRequestManagement bool) bool {
	return account.Enabled && account.Role.Valid() && (account.Allows(RequestManage) || hasRequestManagement)
}

func (patient Patient) Capabilities() []Capability {
	if patient.Blocked {
		return []Capability{PatientReadSelf}
	}
	return []Capability{PatientReadSelf, PatientUpdateSelf, ConsultationCreate, MessageSend, BookingCreate}
}

func (patient Patient) Authorize(ownerID string, capability Capability) error {
	if patient.ID == "" || patient.ID != ownerID {
		return ErrNotFound
	}
	switch capability {
	case PatientReadSelf:
		return nil
	case PatientUpdateSelf, ConsultationCreate, MessageSend, BookingCreate:
		if patient.Blocked {
			return ErrAccountBlocked
		}
		return nil
	default:
		return ErrForbidden
	}
}

// AuthorizePatient reloads the account for each operation, including frames
// from an established socket. Write modules must also check inside their
// transaction under the patient lock before modifying domain data.
func (s *Service) AuthorizePatient(ctx context.Context, session, ownerID string, capability Capability) (Patient, error) {
	patient, err := s.PatientSession(ctx, session)
	if err != nil {
		return Patient{}, err
	}
	if err := patient.Authorize(ownerID, capability); err != nil {
		return Patient{}, err
	}
	return patient, nil
}

func (s *Service) AuthorizeStaff(ctx context.Context, session string, capability Capability) (Staff, error) {
	account, err := s.StaffSession(ctx, session)
	if err != nil {
		return Staff{}, err
	}
	if !account.Allows(capability) {
		return Staff{}, ErrForbidden
	}
	return account, nil
}
