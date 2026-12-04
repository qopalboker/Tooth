import type { Locale } from "@bita/ui";
import { readPatientAPI, type PatientAccount } from "../../patient-session";
import { consultationIssues } from "../consultation/issues";
import type { AppointmentRequest } from "./payment-request";
import { requestStatus } from "./request-history";

type ConversationSummary = {
  has_unread: boolean;
  latest: {
    id: string;
    issue_type: keyof typeof consultationIssues;
    title: string;
    status: "active" | "closed";
    updated_at: string;
  } | null;
};

type NextVisit = { appointment: { starts_at: string; doctor?: string } | null };

export async function PatientDashboard({ locale, account }: { locale: Locale; account: PatientAccount }) {
  const [chats, next, requests] = await Promise.all([
    readPatientAPI<ConversationSummary>(locale, "/patient/conversations/summary"),
    readPatientAPI<NextVisit>(locale, "/patient/appointments/next"),
    readPatientAPI<AppointmentRequest[]>(locale, "/patient/appointment-requests"),
  ]);
  const fa = locale === "fa";
  const root = `/${locale}/portal`;
  const time = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    dateStyle: "medium", timeStyle: "short", timeZone: "Asia/Tehran",
  });
  const chat = chats.data?.latest;
  const visit = next.data?.appointment;
  const request = requests.data?.[0];
  const failed = fa ? "دریافت اطلاعات ممکن نشد." : "This information could not be loaded.";

  return <div className="grid gap-3 sm:grid-cols-2">
    <section className="grid content-start gap-2 rounded-lg border border-border p-3">
      <h2 className="font-semibold">{fa ? "آخرین گفتگو" : "Latest conversation"}</h2>
      {chat ? <>
        <a className="focus-ring underline" href={`${root}/chat/${chat.id}`}>
          {consultationIssues[chat.issue_type]?.[fa ? 0 : 1] ?? chat.title}
        </a>
        <p>{chat.status === "active" ? (fa ? "فعال" : "Active") : (fa ? "بسته" : "Closed")}</p>
        <time dateTime={chat.updated_at}>{time.format(new Date(chat.updated_at))}</time>
      </> : chats.data ? <p>{fa ? "هنوز گفتگویی ثبت نشده است." : "No conversations yet."}</p> : <p role="alert">{failed}</p>}
    </section>
    <section className="grid content-start gap-2 rounded-lg border border-border p-3">
      <h2 className="font-semibold">{fa ? "نوبت بعدی" : "Next appointment"}</h2>
      {visit ? <>
        <a className="focus-ring underline" href={`${root}/requests`}>
          <time dateTime={visit.starts_at}>{time.format(new Date(visit.starts_at))}</time>
        </a>
        {visit.doctor && <p><bdi>{visit.doctor}</bdi></p>}
      </> : next.data ? <p>{fa ? "نوبت قطعی پیش رو ندارید." : "No confirmed appointment coming up."}</p> : <p role="alert">{failed}</p>}
    </section>
    <section className="grid content-start gap-2 rounded-lg border border-border p-3">
      <h2 className="font-semibold">{fa ? "اعلان‌ها و وضعیت‌ها" : "Notifications and status"}</h2>
      {chats.data?.has_unread && <a className="focus-ring underline" href={`${root}/chat`}>
        {fa ? "پیام خوانده‌نشده دارید." : "You have an unread message."}
      </a>}
      {request && <p>{fa ? "آخرین درخواست نوبت" : "Latest booking request"}{" "}
        <a className="focus-ring underline" href={`${root}/requests?request=${request.appointment_request_id}`}>
          {requestStatus[locale][request.status]}
        </a>
      </p>}
      {!chats.data || !requests.data ? <p role="alert">{failed}</p> :
        !request && !chats.data.has_unread && <p>{fa ? "اعلان تازه‌ای برای نمایش نیست." : "No updates to display."}</p>}
    </section>
    <section className="grid content-start gap-2 rounded-lg border border-border p-3">
      <h2 className="font-semibold">{fa ? "حساب بیمار" : "Patient account"}</h2>
      <p className="break-words"><bdi>{account.first_name} {account.last_name}</bdi></p>
      <p>{account.blocked ? (fa ? "مسدود" : "Blocked") : (fa ? "فعال" : "Active")}</p>
      <a className="focus-ring underline" href={`${root}/settings`}>{fa ? "تنظیمات حساب" : "Account settings"}</a>
    </section>
  </div>;
}
