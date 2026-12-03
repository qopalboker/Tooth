import { PanelShell, type Locale, type Tab } from "@bita/ui";
import { readPatientAPI, requirePatient } from "../../patient-session";
import { BookingSelection, type Eligibility } from "./booking-selection";
import { PatientChat } from "./patient-chat";
import { PatientSettings } from "./patient-settings";
import { PaymentRequest, type AppointmentRequest } from "./payment-request";
import { RequestHistory, requestStatus } from "./request-history";

export async function PortalScreen({ locale, tab, conversationID, start, requestID }: {
  locale: Locale; tab: Tab; conversationID?: string; start?: boolean; requestID?: string;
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
  const eligible = visits?.data?.some((visit) => !conversationID || visit.conversation_id === conversationID);
  const today = new Intl.DateTimeFormat("sv-SE", { timeZone: "Asia/Tehran" }).format(new Date());

  return <PanelShell locale={locale} realm="patient" active={tab}>
    {account.blocked && <p className="rounded-lg bg-sage p-3" role="status">
      {fa ? "حساب شما مسدود است. می‌توانید سوابق خود را مشاهده کنید." : "Your account is blocked. You can still view your history."}
    </p>}
    {tab === "dashboard" && <>
      <p className="font-semibold">{account.first_name} {account.last_name}</p>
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
      <RequestHistory locale={locale} items={history?.data?.map((item) => ({
        id: item.appointment_request_id, type: "booking", status: requestStatus[locale][item.status],
        href: `/${locale}/portal/requests?request=${item.appointment_request_id}`,
      })) ?? []} />
    </>}
    {tab === "settings" && <PatientSettings locale={locale} account={account} />}
  </PanelShell>;
}
