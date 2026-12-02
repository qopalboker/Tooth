"use client";

import type { Locale } from "@bita/ui";
import { useRef, useState, type FormEvent } from "react";

type OfficeWindow = { start: string; end: string };
type DateException = { date: string; windows: OfficeWindow[] };
type ScheduleUpdate = {
  version: number;
  default_duration_minutes: number;
  rules: { weekday: number; windows: OfficeWindow[] }[];
  exceptions: DateException[];
};
export type ClinicSchedule = ScheduleUpdate & {
  time_zone: string;
  slot_interval_minutes: number;
  capacity_per_doctor: number;
  booking_horizon_days: number;
  allowed_duration_minutes: number[];
  updated_at?: string;
};

const weekdays = {
  fa: ["یکشنبه", "دوشنبه", "سه‌شنبه", "چهارشنبه", "پنجشنبه", "جمعه", "شنبه"],
  en: ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"],
};
const weekOrder = { fa: [6, 0, 1, 2, 3, 4, 5], en: [1, 2, 3, 4, 5, 6, 0] };
const path = "/api/v1/staff/calendar/schedule";
const input = "control focus-ring w-full min-w-0";

function clockValue(value: string) {
  return value
    .replace(/[۰-۹]/g, (digit) => String("۰۱۲۳۴۵۶۷۸۹".indexOf(digit)))
    .replace(/[٠-٩]/g, (digit) => String("٠١٢٣٤٥٦٧٨٩".indexOf(digit)));
}

function OfficeWindows({ locale, windows, onChange }: {
  locale: Locale; windows: OfficeWindow[]; onChange: (windows: OfficeWindow[]) => void;
}) {
  const fa = locale === "fa";
  const fields = ["start", "end"] as const;
  const labels = fa ? { start: "شروع", end: "پایان" } : { start: "Start", end: "End" };

  return <div className="grid gap-2">
    {windows.length === 0 && <p>{fa ? "تعطیل" : "Closed"}</p>}
    {windows.map((window, index) => <div key={index} className="grid grid-cols-2 items-end gap-2 sm:flex sm:flex-wrap">
      {fields.map((field) => <label key={field} className="grid min-w-0 gap-1">
        {labels[field]}
        <input className={`${input} sm:w-24`} dir="ltr" inputMode="text" placeholder="HH:MM"
          pattern="[0-9]{2}:[0-9]{2}" maxLength={5} value={window[field]} required
          onChange={(event) => {
            const value = clockValue(event.target.value);
            onChange(windows.map((item, position) => position === index ? { ...item, [field]: value } : item));
          }} />
      </label>)}
      <button className="control focus-ring col-span-2 justify-self-start" type="button"
        onClick={() => onChange(windows.filter((_, position) => position !== index))}>
        {fa ? "حذف بازه کاری" : "Remove working period"}
      </button>
    </div>)}
    <button className="control focus-ring justify-self-start" type="button"
      onClick={() => onChange([...windows, { start: "", end: "" }])}>
      {fa ? "افزودن بازه کاری" : "Add working period"}
    </button>
  </div>;
}

function editable(schedule: ClinicSchedule): ScheduleUpdate {
  const { version, default_duration_minutes, rules, exceptions } = schedule;
  return { version, default_duration_minutes, rules, exceptions };
}

export function ClinicScheduleForm({ locale, csrf, initial }: { locale: Locale; csrf: string; initial: ClinicSchedule }) {
  const [draft, setDraft] = useState(() => editable(initial));
  const [saved, setSaved] = useState(() => editable(initial));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [success, setSuccess] = useState(false);
  const intent = useRef<{ body: string; key: string } | null>(null);
  const fa = locale === "fa";
  const body = JSON.stringify(draft);
  const dirty = body !== JSON.stringify(saved);

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy || !dirty) return;
    if (intent.current?.body !== body) intent.current = { body, key: crypto.randomUUID() };
    setBusy(true);
    setError("");
    setSuccess(false);
    try {
      const response = await fetch(path, {
        method: "PUT",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": intent.current.key },
        body,
        signal: AbortSignal.timeout(10_000),
      });
      if (response.status === 409) {
        setError(fa ? "برنامه تغییر کرده است. قبل از ویرایش دوباره، صفحه را تازه‌سازی کنید."
          : "The schedule has changed. Reload the page before editing again.");
        return;
      }
      if (response.status === 422) {
        setError(fa ? "مدت نوبت، تاریخ‌های یکتا و بازه‌های کاری بدون هم‌پوشانی را بررسی کنید."
          : "Check the duration, distinct dates, and working periods for overlap or invalid times.");
        return;
      }
      if (!response.ok) throw new Error("Schedule update failed");
      const result = editable(await response.json() as ClinicSchedule);
      setDraft(result);
      setSaved(result);
      intent.current = null;
      setSuccess(true);
    } catch {
      setError(fa ? "ذخیره برنامه تأیید نشد. دوباره تلاش کنید." : "The save could not be confirmed. Try again.");
    } finally {
      setBusy(false);
    }
  }

  function setDay(weekday: number, windows: OfficeWindow[]) {
    setDraft((current) => {
      const rules = current.rules.filter((rule) => rule.weekday !== weekday);
      if (windows.length > 0) rules.push({ weekday, windows });
      return { ...current, rules: rules.sort((a, b) => a.weekday - b.weekday) };
    });
  }

  function editException(index: number, change: Partial<DateException>) {
    setDraft((current) => ({
      ...current, exceptions: current.exceptions.map((item, position) => position === index ? { ...item, ...change } : item),
    }));
  }

  return <section className="grid gap-3" aria-labelledby="clinic-schedule-heading">
    <h2 className="text-xl font-semibold" id="clinic-schedule-heading">{fa ? "برنامه کاری مطب" : "Clinic schedule"}</h2>
    <p>{fa ? "ساعت‌ها به وقت تهران هستند. برای استراحت، بین دو بازه کاری فاصله بگذارید."
      : "Hours are in Tehran time. Leave a gap between working periods for a break."}</p>
    <dl className="grid gap-3 sm:grid-cols-3">
      {[
        [fa ? "فاصله شروع نوبت‌ها (دقیقه)" : "Start interval (minutes)", initial.slot_interval_minutes],
        [fa ? "ظرفیت هم‌زمان هر پزشک" : "Simultaneous bookings per doctor", initial.capacity_per_doctor],
        [fa ? "افق رزرو (روز)" : "Booking horizon (days)", initial.booking_horizon_days],
      ].map(([label, value]) => <div key={label}>
        <dt>{label}</dt>
        <dd className="font-semibold">{Number(value).toLocaleString(fa ? "fa-IR" : "en-GB")}</dd>
      </div>)}
    </dl>
    <form className="grid gap-4" method="post" onSubmit={(event) => void save(event)}>
      <fieldset disabled={busy} className="grid min-w-0 gap-5">
        <label className="grid max-w-xs gap-1 font-medium">
          {fa ? "مدت پیش‌فرض نوبت (دقیقه)" : "Default appointment duration (minutes)"}
          <select className={input} value={draft.default_duration_minutes}
            onChange={(event) => setDraft((current) => ({
              ...current, default_duration_minutes: Number(event.target.value),
            }))}>
            {initial.allowed_duration_minutes.map((minutes) =>
              <option key={minutes} value={minutes}>{minutes.toLocaleString(fa ? "fa-IR" : "en-GB")}</option>)}
          </select>
        </label>
        <div className="grid gap-2">
          <h3 className="font-semibold">{fa ? "ساعات کاری هفته" : "Weekly working hours"}</h3>
          <div className="grid gap-2">
            {weekOrder[locale].map((weekday) => <fieldset className="min-w-0 rounded-lg border border-border p-3" key={weekday}>
              <legend className="px-1 font-medium">{weekdays[locale][weekday]}</legend>
              <OfficeWindows locale={locale} windows={draft.rules.find((rule) => rule.weekday === weekday)?.windows ?? []}
                onChange={(windows) => setDay(weekday, windows)} />
            </fieldset>)}
          </div>
        </div>
        <div className="grid gap-2">
          <h3 className="font-semibold">{fa ? "تعطیلی‌ها و تغییر ساعات" : "Holidays and date overrides"}</h3>
          <p>{fa ? "بازه‌های این بخش جایگزین ساعات عادی آن تاریخ می‌شوند. برای تعطیلی، بازه‌ای وارد نکنید."
            : "These periods replace normal hours on the selected date. Leave the periods empty for a holiday."}</p>
          {draft.exceptions.map((exception, index) => <div className="grid gap-2 rounded-lg border border-border p-3" key={index}>
            <label className="grid max-w-xs gap-1">
              {fa ? "تاریخ میلادی" : "Date"}
              <input className={input} type="date" dir="ltr" value={exception.date} required
                onChange={(event) => editException(index, { date: event.target.value })} />
            </label>
            <OfficeWindows locale={locale} windows={exception.windows} onChange={(windows) => editException(index, { windows })} />
            <button className="control focus-ring justify-self-start" type="button"
              onClick={() => setDraft((current) => ({
                ...current, exceptions: current.exceptions.filter((_, position) => position !== index),
              }))}>{fa ? "حذف استثنا" : "Remove override"}</button>
          </div>)}
          <button className="control focus-ring justify-self-start" type="button"
            onClick={() => setDraft((current) => ({
              ...current, exceptions: [...current.exceptions, { date: "", windows: [] }],
            }))}>{fa ? "افزودن استثنا" : "Add date override"}</button>
        </div>
        <button className="control focus-ring justify-self-start font-semibold disabled:opacity-50" type="submit" disabled={!dirty}>
          {fa ? "ذخیره برنامه" : "Save schedule"}
        </button>
      </fieldset>
      {error && <p role="alert">{error}</p>}
      <p role="status">{busy ? (fa ? "در حال ذخیره…" : "Saving…")
        : success && !dirty ? (fa ? "برنامه ذخیره شد." : "Schedule saved.") : ""}</p>
    </form>
  </section>;
}
