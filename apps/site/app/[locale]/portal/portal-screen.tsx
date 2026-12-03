import { NoShowFollowUps, PanelShell, type Locale, type NoShowPage, type Tab } from "@bita/ui";
import { readPatientAPI, requirePatient } from "../../patient-session";
import { PatientAppointmentActions, type PatientAppointment, type PatientAppointmentChange } from "./appointment-actions";
import { BookingSelection, type Eligibility } from "./booking-selection";
import { PatientChat } from "./patient-chat";
import { PatientDashboard } from "./patient-dashboard";
import { PatientSettings } from "./patient-settings";
import { PaymentRequest, type AppointmentRequest } from "./payment-request";
import { RequestHistory, requestStatus } from "./request-history";

export async function PortalScreen({ locale, tab, conversationID, start, requestID, noShowBefore }: {
  locale: Locale; tab: Tab; conversationID?: string; start?: boolean; requestID?: string; noShowBefore?: string;
}) {
  const account = await requirePatient(locale);
  const fa = locale === "fa";
  const canStart = account.capabilities.includes("consultation.create");
  const needsVisitList = account.capabilities.includes("booking.create") &&
    (tab === "requests" || tab === "dashboard" || !!conversationID);
  const visits = needsVisitList ? await readPatientAPI<Eligibility[]>(locale, "/patient/visit-eligibilities") : null;
  const request = tab === "requests" && requestID
    ? await readPatientAPI<AppointmentRequest>(locale, `/patient/appointment-requests/${requestID}`) : null;
  const history = tab === "requests" && !requestID
    ? await readPatientAPI<AppointmentRequest[]>(locale, "/patient/appointment-requests") : null;
  const [appointments, changes, noShows] = tab === "requests" && !requestID ? await Promise.all([
    readPatientAPI<PatientAppointment[]>(locale, "/patient/appointments"),
    readPatientAPI<PatientAppointmentChange[]>(locale, "/patient/appointment-changes"),
    readPatientAPI<NoShowPage>(locale, `/patient/no-show-followups?before=${noShowBefore ?? ""}`),
  ]) : [null, null, null];
  const changeStatuses = fa
    ? { pending_review: "در انتظار بررسی", approved: "تأییدشده", rejected: "ردشده", cancelled: "لغوشده", needs_alternative: "نیازمند زمان جایگزین" }
    : { pending_review: "Awaiting review", approved: "Approved", rejected: "Declined", cancelled: "Cancelled", needs_alternative: "Another time needed" };
  const cancelReasons: Record<string, string> = fa
    ? { patient_cancelled: "به درخواست بیمار", doctor_cancelled: "به درخواست پزشک", account_blocked: "مسدود شدن حساب" }
    : { patient_cancelled: "Requested by the patient", doctor_cancelled: "Requested by the doctor", account_blocked: "Account blocked" };
  const requestDate = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    timeZone: "Asia/Tehran", dateStyle: "medium", timeStyle: "short",
  });
  const eligible = visits?.data?.some((visit) => !conversationID || visit.conversation_id === conversationID);
  const today = new Intl.DateTimeFormat("sv-SE", { timeZone: "Asia/Tehran" }).format(new Date());

  return <PanelShell locale={locale} realm="patient" active={tab}>
    {account.blocked && <p className="rounded-lg bg-sage p-3" role="status">
      {fa ? "حساب شما مسدود است. می‌توانید سوابق خود را مشاهده کنید." : "Your account is blocked. You can still view your history."}
    </p>}
    {tab === "dashboard" && <>
      <PatientDashboard locale={locale} account={account} />
      {canStart && <a className="control focus-ring" href={`/${locale}/portal/chat?new=1`}>
        {fa ? "شروع مشاوره رایگان" : "Start a free consultation"}
      </a>}
    </>}
    {eligible && tab !== "requests" && <a className="control focus-ring" href={`/${locale}/portal/requests`}>
      {fa ? "انتخاب زمان مراجعه" : "Choose a visit time"}
    </a>}
    {tab === "chat" && <PatientChat key={conversationID ?? (start ? "start" : "inbox")}
      locale={locale} account={account} conversationID={conversationID} start={start} />}
    {tab === "requests" && requestID && (request?.data
      ? <PaymentRequest key={requestID} initial={request.data} locale={locale} csrf={account.csrf_token} blocked={account.blocked} />
      : <p role="alert">{fa ? "دریافت وضعیت درخواست ممکن نشد." : "The request status could not be loaded."}</p>)}
    {tab === "requests" && !requestID && <>
      {visits?.data === null && <p role="alert">{fa ? "دریافت مجوز مراجعه ممکن نشد." : "Visit eligibility could not be loaded."}</p>}
      {!!visits?.data?.length && <section className="grid gap-3">
        <h2 className="text-xl font-semibold">{fa ? "انتخاب زمان مراجعه" : "Choose a visit time"}</h2>
        {visits.data.map((visit) => <BookingSelection key={visit.id} locale={locale} eligibility={visit}
          csrf={account.csrf_token} initialDay={today} />)}
      </section>}
      {history?.data === null && <p role="alert">{fa ? "دریافت سوابق ممکن نشد." : "Request history could not be loaded."}</p>}
      <PatientAppointmentActions items={appointments?.data ?? []} changes={changes?.data ?? []}
        blocked={account.blocked} locale={locale} csrf={account.csrf_token} />
      {noShows?.data && (noShows.data.items.length > 0 || noShowBefore) &&
        <NoShowFollowUps locale={locale} realm="patient" page={noShows.data} csrf={account.blocked ? undefined : account.csrf_token}
          nextHref={noShows.data.next_before
            ? `/${locale}/portal/requests?no_show_before=${noShows.data.next_before}#no-show-followups` : undefined} />}
      {noShows?.data === null && <p role="alert">{fa ? "دریافت پیگیری عدم مراجعه ممکن نشد." : "Missed appointment follow-ups could not be loaded."}</p>}
      {(appointments?.data === null || changes?.data === null) && <p role="alert">
        {fa ? "دریافت نوبت‌ها و تغییرات ممکن نشد." : "Appointments and changes could not be loaded."}
      </p>}
      <RequestHistory locale={locale} items={[
        ...(history?.data?.map((item) => ({
          id: item.appointment_request_id, type: "booking" as const, status: requestStatus[locale][item.status],
          href: `/${locale}/portal/requests?request=${item.appointment_request_id}`,
          cancel_reason: item.decision_reason ? cancelReasons[item.decision_reason] : undefined,
        })) ?? []),
        ...(changes?.data?.map((change) => ({
          id: change.id, type: change.type, status: changeStatuses[change.status],
          time: requestDate.format(new Date(change.requested_start ?? change.previous_start)),
          cancel_reason: change.reason ? cancelReasons[change.reason] : undefined,
        })) ?? []),
      ]} />
    </>}
    {tab === "settings" && <PatientSettings locale={locale} account={account} />}
  </PanelShell>;
}
