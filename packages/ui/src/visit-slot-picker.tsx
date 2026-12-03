"use client";

import { useEffect, useState } from "react";
import type { Locale } from "./locale";

type Slot = { starts_at: string; ends_at: string };

export function VisitSlotPicker({ locale, endpoint, selected, onSelect }: {
  locale: Locale;
  endpoint: string;
  selected: string;
  onSelect: (value: string) => void;
}) {
  const fa = locale === "fa";
  const today = new Intl.DateTimeFormat("sv-SE", { timeZone: "Asia/Tehran" }).format(new Date());
  const [day, setDay] = useState(today);
  const [result, setResult] = useState<{ key: string; slots?: Slot[] }>();
  const key = endpoint + day;
  const time = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    timeZone: "Asia/Tehran", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
  });

  useEffect(() => {
    if (!day) return;
    const controller = new AbortController();
    const date = new Date(`${day}T00:00:00Z`);
    date.setUTCDate(date.getUTCDate() + 1);
    const query = new URLSearchParams({ from: day, to: date.toISOString().slice(0, 10) });
    const separator = endpoint.includes("?") ? "&" : "?";
    fetch(`${endpoint}${separator}${query}`, { cache: "no-store", signal: controller.signal })
      .then(async (response) => {
        if (!response.ok) throw new Error("Availability unavailable");
        const slots: Slot[] = await response.json();
        if (!controller.signal.aborted) setResult({ key, slots });
      }).catch(() => {
        if (!controller.signal.aborted) setResult({ key });
      });
    return () => controller.abort();
  }, [day, endpoint, key]);

  return <div className="grid gap-2">
    <label className="grid gap-1">
      {fa ? "تاریخ جایگزین (میلادی)" : "New date (Gregorian)"}
      <input className="control focus-ring w-full max-w-xs" type="date" min={today} value={day}
        onChange={(event) => { setDay(event.target.value); onSelect(""); }} required />
    </label>
    {day && result?.key !== key && <p role="status">{fa ? "در حال دریافت زمان‌ها…" : "Loading times…"}</p>}
    {day && result?.key === key && (result.slots
      ? (result.slots.length ? <label className="grid gap-1">
        {fa ? "زمان آزاد به وقت تهران" : "Available time in Tehran"}
        <select className="control focus-ring w-full max-w-xs" value={selected} required onChange={(event) => onSelect(event.target.value)}>
          <option value="">{fa ? "انتخاب ساعت" : "Select a time"}</option>
          {result.slots.map((slot) => <option value={slot.starts_at} key={slot.starts_at}>
            {time.format(new Date(slot.starts_at))} – {time.format(new Date(slot.ends_at))}
          </option>)}
        </select>
      </label> : <p>{fa ? "این روز زمان آزادی ندارد." : "There are no available times on this date."}</p>)
      : <p role="alert">{fa ? "دریافت زمان‌های آزاد ممکن نشد." : "Available times could not be loaded."}</p>)}
  </div>;
}
