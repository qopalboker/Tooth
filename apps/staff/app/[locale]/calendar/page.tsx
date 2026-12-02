import { isLocale } from "@bita/ui";
import { notFound } from "next/navigation";
import { StaffScreen } from "../../staff-screen";
import { readStaffAPI, requireStaff } from "../../staff-session";

type Entry = {
  id: string;
  starts_at: string;
  ends_at: string;
  status: "confirmed" | "pending_review";
};
const views = ["day", "week", "month", "list"] as const;
const todayInTehran = new Intl.DateTimeFormat("sv-SE", { timeZone: "Asia/Tehran" });
const persianDay = new Intl.DateTimeFormat("en-u-ca-persian", { timeZone: "UTC", day: "numeric" });

function addDays(date: Date, count: number) {
  const next = new Date(date);
  next.setUTCDate(next.getUTCDate() + count);
  return next;
}

function dateKey(date: Date) {
  return date.toISOString().slice(0, 10);
}

function parseDate(value: string) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value) || value.startsWith("0000")) return null;
  const date = new Date(`${value}T00:00:00Z`);
  return Number.isNaN(date.valueOf()) || dateKey(date) !== value ? null : date;
}

export default async function Calendar({ params, searchParams }: {
  params: Promise<{ locale: string }>;
  searchParams: Promise<{ date?: string; view?: string }>;
}) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  const account = await requireStaff(locale);
  const query = await searchParams;
  const fa = locale === "fa";
  const labels = fa ? { day: "روز", week: "هفته", month: "ماه", list: "فهرست" }
    : { day: "Day", week: "Week", month: "Month", list: "List" };
  const view = views.find((item) => item === query.view) ?? "day";
  const today = todayInTehran.format(new Date());
  const anchor = parseDate(query.date ?? today) ?? new Date(`${today}T00:00:00Z`);
  const weekOffset = (anchor.getUTCDay() + 1) % 7;
  const monthStart = addDays(anchor, 1 - Number(persianDay.format(anchor)));
  const from = view === "month" ? monthStart : view === "week" ? addDays(anchor, -weekOffset) : anchor;
  const counts = { day: 1, week: 7, list: 30, month: 31 };
  let to = addDays(from, counts[view]);
  if (view === "month") {
    to = addDays(from, 29);
    while (Number(persianDay.format(to)) !== 1) to = addDays(to, 1);
  }
  const days: Date[] = [];
  for (let day = from; day < to; day = addDays(day, 1)) days.push(day);

  const { data } = await readStaffAPI<Entry[]>(locale, `/staff/calendar?from=${dateKey(from)}&to=${dateKey(to)}`);
  const dayLabel = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    calendar: "persian", timeZone: "UTC", weekday: "short", day: "numeric", month: "short",
  });
  const hour = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    timeZone: "Asia/Tehran", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
  });
  const dayEntries = new Map<string, Entry[]>();
  for (const entry of data ?? []) {
    const key = todayInTehran.format(new Date(entry.starts_at));
    const entries = dayEntries.get(key) ?? [];
    entries.push(entry);
    dayEntries.set(key, entries);
  }
  const period = view === "week" || view === "month";
  const visibleDays = view === "list" ? days.filter((day) => dayEntries.has(dateKey(day))) : days;
  const go = (date: Date) => `/${locale}/calendar?view=${view}&date=${dateKey(date)}`;

  return <StaffScreen locale={locale} account={account} tab="requests">
    <h2 className="text-xl font-semibold">{fa ? "تقویم نوبت‌های مراجعه" : "Appointment calendar"}</h2>
    <form className="flex flex-wrap items-end gap-3" action={`/${locale}/calendar`}>
      <label className="grid gap-1">
        {fa ? "نما" : "View"}
        <select className="control focus-ring" name="view" defaultValue={view}>
          {views.map((option) => <option key={option} value={option}>{labels[option]}</option>)}
        </select>
      </label>
      <label className="grid gap-1">
        {fa ? "تاریخ میلادی" : "Gregorian date"}
        <input className="control focus-ring" type="date" name="date" defaultValue={dateKey(anchor)} required />
      </label>
      <button className="control focus-ring" type="submit">{fa ? "نمایش" : "Show"}</button>
    </form>
    <nav className="flex flex-wrap gap-3" aria-label={fa ? "بازه تقویم" : "Calendar period"}>
      <a className="control focus-ring" href={go(addDays(from, view === "month" ? -1 : -counts[view]))}>
        {fa ? "بازه قبل" : "Previous period"}
      </a>
      <a className="control focus-ring" href={go(to)}>{fa ? "بازه بعد" : "Next period"}</a>
    </nav>
    {data === null && <p role="alert">{fa ? "تقویم در دسترس نیست." : "The calendar is unavailable."}</p>}
    {data?.length === 0 && <p>{fa ? "نوبتی برای نمایش وجود ندارد." : "There are no appointments to display."}</p>}
    {data && <div className={period ? "grid gap-2 xl:grid-cols-7" : "grid gap-3"}>
      {view === "month" && Array.from({ length: (from.getUTCDay() + 1) % 7 }, (_, index) =>
        <div key={index} aria-hidden="true" className="hidden xl:block" />)}
      {visibleDays.map((day) => {
        const entries = dayEntries.get(dateKey(day)) ?? [];
        return <section className={`${period && entries.length === 0 ? "hidden xl:block " : ""}min-w-0 rounded-lg border border-border p-3`}
          key={dateKey(day)}>
          <h3 className="font-semibold"><time dateTime={dateKey(day)}>{dayLabel.format(day)}</time></h3>
          <ul className="grid gap-2">
            {entries.map((entry) => <li key={entry.id}>
              <time dateTime={entry.starts_at}>{hour.format(new Date(entry.starts_at))}</time>
              {" – "}<time dateTime={entry.ends_at}>{hour.format(new Date(entry.ends_at))}</time>
              <p>{entry.status === "confirmed" ? (fa ? "تأییدشده" : "Confirmed") : (fa ? "در انتظار بررسی" : "Pending review")}</p>
            </li>)}
          </ul>
        </section>;
      })}
    </div>}
  </StaffScreen>;
}
