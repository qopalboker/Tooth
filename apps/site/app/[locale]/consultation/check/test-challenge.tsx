"use client";

import type { Locale } from "@bita/ui";
import { useState } from "react";
import { ArCaptcha } from "../arcaptcha";

export function TestChallenge({ locale, siteKey }: { locale: Locale; siteKey: string }) {
  const [token, setToken] = useState("");
  return <>
    <ArCaptcha locale={locale} siteKey={siteKey} onToken={setToken} />
    {token && <label className="grid gap-1">
      {locale === "fa" ? "توکن را در بخش بررسی اتصال پنل وارد کنید." : "Copy this token into the panel’s connection check."}
      <input className="control focus-ring min-w-0" dir="ltr" value={token} readOnly onFocus={(event) => event.target.select()} />
    </label>}
  </>;
}
