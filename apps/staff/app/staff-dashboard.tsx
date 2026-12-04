import type { Locale, NoShowPage } from "@bita/ui";
import type { StaffAppointmentChange } from "./appointment-workflow";
import type { BookingReview } from "./booking-queue";
import { readStaffAPI, type StaffAccount } from "./staff-session";

type Visit = { id: string; starts_at: string; status: string; patient_name: string };
type Agenda = { today: Visit[]; upcoming: Visit[]; actions_today: number };
type RecentChat = { id: string; issue_type: string; title: string; updated_at: string; unread?: boolean };

export async function StaffDashboard({ locale, account }: { locale: Locale; account: StaffAccount }) {
  const canChat = account.capabilities.includes("conversation.read");
  const canSchedule = account.capabilities.includes("appointment.manage");
  const [agenda, queue, changes, conversations, noShows] = await Promise.all([
    canSchedule ? readStaffAPI<Agenda>(locale, "/staff/appointments/agenda") : null,
    canSchedule ? readStaffAPI<BookingReview[]>(locale, "/staff/appointment-requests") : null,
    canSchedule ? readStaffAPI<StaffAppointmentChange[]>(locale, "/staff/appointment-changes") : null,
    canChat ? readStaffAPI<{ items: RecentChat[] }>(locale, "/staff/conversations?recent=true") : null,
    canSchedule ? readStaffAPI<NoShowPage>(locale, "/staff/no-show-followups?pending=true") : null,
  ]);
  const fa = locale === "fa";
  const root = `/${locale}`;
  const time = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    dateStyle: "medium", timeStyle: "short", timeZone: "Asia/Tehran",
  });
  const number = new Intl.NumberFormat(locale);
  const failed = fa ? "دریافت اطلاعات ممکن نشد." : "This information could not be loaded.";
  const pending = [
    ...(noShows?.data?.items ?? []).map((item) => ({
      id: item.id, patient: item.patient_name, time: item.starts_at, type: "no_show",
    })),
    ...(queue?.data ?? []).map((item) => ({
      id: item.appointment_request_id, patient: item.patient_name, time: item.starts_at, type: "booking",
    })),
    ...(changes?.data ?? []).filter((item) => item.status === "pending_review" || item.status === "needs_alternative")
      .map((item) => ({
        id: item.id, patient: item.patient_name, time: item.requested_start ?? item.previous_start, type: item.type,
      })),
  ];
  const requestTypes: Record<string, string> = fa
    ? { booking: "رزرو", cancel: "لغو", reschedule: "تغییر زمان", no_show: "پیگیری عدم مراجعه" }
    : { booking: "Booking", cancel: "Cancellation", reschedule: "Reschedule", no_show: "Missed appointment follow-up" };
  const statuses: Record<string, string> = fa
    ? { confirmed: "قطعی", pending_review: "در انتظار بررسی", cancelled: "لغوشده", no_show: "عدم مراجعه" }
    : { confirmed: "Confirmed", pending_review: "Awaiting review", cancelled: "Cancelled", no_show: "No-show" };
  const issueTypes: Record<string, string> = {
    tooth_pain: "درد دندان", after_root_canal: "ناراحتی پس از درمان ریشه", other: "مشکل دیگر",
  };
  const visitList = (items: Visit[]) => items.length ? <ul className="grid gap-2">
    {items.map((item) => <li className="grid gap-1" key={item.id}>
      <p className="break-words"><bdi>{item.patient_name}</bdi> · {statuses[item.status] ?? item.status}</p>
      <time dateTime={item.starts_at}>{time.format(new Date(item.starts_at))}</time>
    </li>)}
  </ul> : <p>{fa ? "نوبتی در این بازه ثبت نشده است." : "No appointments in this period."}</p>;

  return <div className="grid gap-3 lg:grid-cols-2">
    {canSchedule && <>
      <section className="grid content-start gap-2 rounded-lg border border-border p-3">
        <h2 className="font-semibold">{fa ? "فعالیت امروز" : "Today’s activity"}</h2>
        {agenda?.data ? <dl className="grid gap-1">
          <div className="flex flex-wrap justify-between gap-2">
            <dt>{fa ? "نوبت‌های ثبت‌شده امروز در تقویم" : "Appointments on today’s schedule"}</dt><dd>{number.format(agenda.data.today.length)}</dd>
          </div>
          <div className="flex flex-wrap justify-between gap-2">
            <dt>{fa ? "اقدامات ثبت‌شده کارکنان روی نوبت‌ها" : "Staff actions on appointments"}</dt><dd>{number.format(agenda.data.actions_today)}</dd>
          </div>
        </dl> : <p role="alert">{failed}</p>}
      </section>
      <section className="grid content-start gap-2 rounded-lg border border-border p-3">
        <h2 className="font-semibold">{fa ? "درخواست‌های در انتظار اقدام" : "Requests awaiting action"}</h2>
        {pending.length > 0 && <ul className="grid gap-2">
          {pending.slice(0, 8).map((item) => <li key={item.id} className="grid gap-1">
            <a className="focus-ring break-words underline" href={`${root}/requests?focus=${item.id}&type=${item.type}#request-${item.id}`}>
              {requestTypes[item.type]} · <bdi>{item.patient}</bdi>
            </a>
            <time dateTime={item.time}>{time.format(new Date(item.time))}</time>
          </li>)}
        </ul>}
        {!queue?.data || !changes?.data || !noShows?.data ? <p role="alert">{failed}</p> :
          !pending.length && <p>{fa ? "درخواستی در صف نیست." : "The queue is empty."}</p>}
        <a className="focus-ring underline" href={`${root}/requests`}>{fa ? "همه درخواست‌ها" : "All requests"}</a>
      </section>
      <section className="grid content-start gap-2 rounded-lg border border-border p-3">
        <h2 className="font-semibold">{fa ? "نوبت‌های امروز" : "Today’s appointments"}</h2>
        {agenda?.data ? visitList(agenda.data.today) : <p role="alert">{failed}</p>}
      </section>
      <section className="grid content-start gap-2 rounded-lg border border-border p-3">
        <h2 className="font-semibold">{fa ? "نوبت‌های پیش رو" : "Upcoming appointments"}</h2>
        {agenda?.data ? visitList(agenda.data.upcoming) : <p role="alert">{failed}</p>}
      </section>
    </>}
    {canChat && <section className="grid content-start gap-2 rounded-lg border border-border p-3">
      <h2 className="font-semibold">{fa ? "گفتگوهای اخیر" : "Recent conversations"}</h2>
      {conversations?.data ? conversations.data.items.length ? <ul className="grid gap-2">
        {conversations.data.items.map((item) => <li key={item.id} className="grid gap-1">
          <a className="focus-ring break-words underline" href={`${root}/chat/${item.id}`}>
            {fa ? issueTypes[item.issue_type] ?? item.title : item.title}
          </a>
          <time dateTime={item.updated_at}>{time.format(new Date(item.updated_at))}</time>
          {item.unread && <p>{fa ? "خوانده‌نشده" : "Unread"}</p>}
        </li>)}
      </ul> : <p>{fa ? "گفتگویی برای نمایش وجود ندارد." : "No conversations to display."}</p> : <p role="alert">{failed}</p>}
    </section>}
  </div>;
}
