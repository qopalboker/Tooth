import { isLocale, PrivateAttachments, RequestHistoryFilters, requestDateFilters, type RequestPage } from "@bita/ui";
import { notFound } from "next/navigation";
import { bookingRecordStatuses, PatientBookingRecord, type BookingRecord } from "../../../patient-booking-record";
import { PatientAccountState, type AccountState } from "../../../patient-account-state";
import { PatientNotes, type PatientNotePage } from "../../../patient-notes";
import { PatientTimeline, type PatientTimelineData } from "../../../patient-timeline";
import { StaffChat } from "../../../staff-chat";
import { StaffScreen } from "../../../staff-screen";
import { readStaffAPI, requireStaff, type StaffPatient } from "../../../staff-session";

export default async function PatientRecord({ params, searchParams }: {
  params: Promise<{ locale: string; id: string }>;
  searchParams: Promise<{ activity_section?: string; activity_before?: string; from?: string; through?: string; status?: string; booking_cursor?: string }>;
}) {
  const { locale, id } = await params;
  if (!isLocale(locale) || !/^[a-f0-9-]{36}$/.test(id)) notFound();
  const account = await requireStaff(locale);
  const root = `/staff/patients/${id}`;
  const state = await readStaffAPI<AccountState>(locale, `${root}/account-state`);
  if (state.status === 403 || state.status === 404) notFound();
  if (!state.data) throw new Error("Patient account state unavailable");
  const readBase = account.capabilities.includes("patient.read.base");
  const canChat = account.capabilities.includes("conversation.read");
  const filters = await searchParams;
  const section = filters.activity_section === "patient" || (filters.activity_section === "conversation" && canChat)
    ? filters.activity_section : "";
  const before = typeof filters.activity_before === "string" && /^[1-9][0-9]{0,18}$/.test(filters.activity_before)
    ? filters.activity_before : "";
  const timelineQuery = new URLSearchParams({ section, before });
  const patient = readBase ? await readStaffAPI<StaffPatient>(locale, root) : null;
  const timeline = readBase ? await readStaffAPI<PatientTimelineData>(locale, `${root}/timeline?${timelineQuery}`) : null;
  const notes = account.capabilities.includes("note.read")
    ? await readStaffAPI<PatientNotePage>(locale, `${root}/notes`) : null;
  const dates = requestDateFilters(filters);
  const status = typeof filters.status === "string" && Object.hasOwn(bookingRecordStatuses[locale], filters.status) ? filters.status : "";
  const cursor = typeof filters.booking_cursor === "string" && /^[a-f0-9-]{36}$/.test(filters.booking_cursor) ? filters.booking_cursor : "";
  const bookings = account.capabilities.includes("appointment.manage")
    ? await readStaffAPI<RequestPage<BookingRecord>>(locale, `${root}/appointment-requests/history?${new URLSearchParams({
      ...dates, status, cursor,
    })}`) : null;
  const href = `/${locale}/patients/${id}`;
  const fa = locale === "fa";
  const localeQuery = new URLSearchParams(Object.entries({
    ...dates, status, booking_cursor: cursor, activity_section: section, activity_before: before,
  }).filter(([, value]) => value));

  return <StaffScreen locale={locale} account={account} tab="dashboard"
    localePath={`/patients/${id}${localeQuery.size ? "?" + localeQuery : ""}`}>
    {patient?.data && <section className="grid gap-2">
      <h2 className="text-xl font-semibold">{patient.data.first_name} {patient.data.last_name}</h2>
      <p><bdi dir="ltr">{patient.data.mobile}</bdi></p>
    </section>}
    {patient && !patient.data && <p role="alert">{fa ? "اطلاعات پایه در دسترس نیست." : "Patient details are unavailable."}</p>}
    {account.capabilities.includes("patient.block") && <PatientAccountState locale={locale} initial={state.data} csrf={account.csrf_token} />}
    {notes?.data && <PatientNotes locale={locale} id={id} csrf={account.csrf_token} initial={notes.data}
      canCreate={account.capabilities.includes("note.create")} canManage={account.capabilities.includes("note.manage")} />}
    {notes && !notes.data && <p role="alert">{fa ? "کامنت‌ها در دسترس نیستند." : "Internal notes are unavailable."}</p>}
    {canChat && <section className="grid gap-2">
      <h2 className="font-semibold">{fa ? "گفتگوهای بیمار" : "Patient conversations"}</h2>
      <StaffChat locale={locale} csrf={account.csrf_token} canClose={false} patientID={id} />
    </section>}
    {account.capabilities.includes("attachment.read") && <PrivateAttachments locale={locale}
      realm="staff" scope={{ patientID: id }} />}
    {bookings?.data && <div id="booking-history" className="grid gap-3">
      <RequestHistoryFilters locale={locale} href={href + "#booking-history"} dates={dates}
        status={{ name: "status", value: status, options: bookingRecordStatuses[locale], label: fa ? "وضعیت رزرو" : "Booking status" }} />
      <PatientBookingRecord locale={locale} items={bookings.data.items} />
      {bookings.data.next_cursor && <a className="focus-ring justify-self-start underline" href={`${href}?${new URLSearchParams({
        ...dates, status, booking_cursor: bookings.data.next_cursor,
      })}#booking-history`}>{fa ? "رزروهای قدیمی‌تر" : "Older bookings"}</a>}
    </div>}
    {bookings?.data && patient?.data && account.capabilities.includes("request.manage") && !state.data.blocked && <a className="control focus-ring"
      href={`/${locale}/requests?patient=${id}`}>{fa ? "رزرو دستی نوبت" : "Book an appointment"}</a>}
    {bookings && !bookings.data && <p role="alert">{fa ? "سوابق رزرو در دسترس نیستند." : "Booking history is unavailable."}</p>}
    {timeline?.data && <PatientTimeline locale={locale} data={timeline.data} section={section} canChat={canChat}
      href={`/${locale}/patients/${id}`} />}
    {timeline && !timeline.data && <p role="alert">{fa ? "سابقه اقدامات در دسترس نیست." : "Activity history is unavailable."}</p>}
  </StaffScreen>;
}
