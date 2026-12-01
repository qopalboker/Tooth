"use client";

import type { Locale } from "@bita/ui";
import { useEffect, useState } from "react";

export function TehranClock({ locale, initial }: { locale: Locale; initial: string }) {
  const [instant, setInstant] = useState(initial);
  useEffect(() => {
    const timer = window.setInterval(() => setInstant(new Date().toISOString()), 1000);
    return () => window.clearInterval(timer);
  }, []);
  const fa = locale === "fa";
  const formatted = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    calendar: "persian", timeZone: "Asia/Tehran",
    year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
  }).format(new Date(instant));

  return <a className="control focus-ring" href={`/${locale}/calendar`} aria-label={fa ? "تقویم و ساعت تهران" : "Calendar and Tehran time"}>
    <time dateTime={instant}>{formatted}</time>
  </a>;
}
