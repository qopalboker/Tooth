"use client";

import type { Locale } from "@bita/ui";
import { useState, type FormEvent } from "react";

export type ArCaptchaStatus = {
  version: number;
  status: "unconfigured" | "configured" | "validation_error";
  verification: "unchecked" | "verified" | "challenge_rejected" | "provider_unavailable";
  key_available: boolean;
};

const copy = {
  fa: {
    heading: "تنظیمات ArCaptcha",
    unconfigured: "تنظیم نشده",
    configured: "تنظیم شده",
    validation_error: "خطا در خواندن کلید ذخیره‌شده",
    unchecked: "در انتظار بررسی اتصال",
    verified: "تأیید سمت سرور موفق شد.",
    challenge_rejected: "چالش پذیرفته نشد. کلیدها را بررسی کنید و چالش تازه بگیرید.",
    provider_unavailable: "پاسخ قابل استفاده از ArCaptcha دریافت نشد.",
    keyMissing: "کلید رمزنگاری تنظیمات در Backend در دسترس نیست.",
    site: "کلید سایت",
    secret: "کلید محرمانه",
    save: "ذخیره کلیدها",
    clear: "پاک کردن تنظیمات",
    openChallenge: "باز کردن چالش آزمایشی",
    token: "توکن چالش آزمایشی",
    check: "بررسی اتصال",
    conflict: "تنظیمات تغییر کرده است. صفحه را تازه‌سازی کنید.",
    error: "عملیات انجام نشد. ورودی را بررسی کنید.",
  },
  en: {
    heading: "ArCaptcha Settings",
    unconfigured: "Unconfigured",
    configured: "Configured",
    validation_error: "Saved keys could not be validated",
    unchecked: "Connection has not been checked",
    verified: "Server verification succeeded.",
    challenge_rejected: "The challenge was rejected. Check the keys and get a new challenge.",
    provider_unavailable: "ArCaptcha did not return a usable response.",
    keyMissing: "The settings encryption key is unavailable in the backend.",
    site: "Site Key",
    secret: "Secret Key",
    save: "Save keys",
    clear: "Clear settings",
    openChallenge: "Open a test challenge",
    token: "Test challenge token",
    check: "Check connection",
    conflict: "The settings have changed. Refresh the page.",
    error: "The operation failed. Check the input and try again.",
  },
};

const settingsPath = "/api/v1/staff/settings/arcaptcha";

export function ArCaptchaSettings({ locale, csrf, initial, publicOrigin }: {
  locale: Locale;
  csrf: string;
  initial: ArCaptchaStatus;
  publicOrigin: string;
}) {
  const text = copy[locale];
  const [settings, setSettings] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<"conflict" | "error">();

  async function send(method: "PUT" | "POST", payload: Record<string, string | boolean>, form?: HTMLFormElement) {
    if (busy) return;
    setBusy(true);
    setError(undefined);
    try {
      const response = await fetch(method === "PUT" ? settingsPath : settingsPath + "/check", {
        method,
        headers: {
          "Content-Type": "application/json", "Idempotency-Key": crypto.randomUUID(), "X-CSRF-Token": csrf,
        },
        body: JSON.stringify({ ...payload, version: settings.version }),
      });
      if (!response.ok) {
        setError(response.status === 409 ? "conflict" : "error");
        return;
      }
      setSettings(await response.json() as ArCaptchaStatus);
    } catch {
      setError("error");
    } finally {
      form?.reset();
      setBusy(false);
    }
  }

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const fields = new FormData(form);
    void send("PUT", { site_key: String(fields.get("site")).trim(), secret_key: String(fields.get("secret")).trim() }, form);
  }

  function check(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    void send("POST", { captcha_token: String(new FormData(form).get("token")).trim() }, form);
  }

  return <section className="grid gap-3" aria-labelledby="arcaptcha-settings-heading">
    <h2 className="text-xl font-semibold" id="arcaptcha-settings-heading">{text.heading}</h2>
    <div role="status">
      <p>{text[settings.status]}</p>
      {settings.status === "configured" && <p>{text[settings.verification]}</p>}
    </div>
    {!settings.key_available && <p role="alert">{text.keyMissing}</p>}
    <form onSubmit={save} method="post">
      <fieldset disabled={busy || !settings.key_available} className="grid min-w-0 max-w-md gap-3">
        <label className="grid gap-1">
          {text.site}
          <input className="control focus-ring min-w-0" name="site" dir="ltr" maxLength={256} autoComplete="off" required />
        </label>
        <label className="grid gap-1">
          {text.secret}
          <input className="control focus-ring min-w-0" name="secret" dir="ltr" type="password"
            autoComplete="new-password" maxLength={256} required />
        </label>
        <button type="submit" className="control focus-ring justify-self-start">{text.save}</button>
      </fieldset>
    </form>
    {settings.status !== "unconfigured" && <button type="button" className="control focus-ring justify-self-start"
      disabled={busy} onClick={() => void send("PUT", { clear: true })}>{text.clear}</button>}
    {settings.status === "configured" && <form onSubmit={check} method="post" className="grid max-w-md gap-3">
      {publicOrigin && <a className="focus-ring justify-self-start underline" target="_blank" rel="noopener noreferrer"
        href={`${publicOrigin}/${locale}/consultation/check`}>{text.openChallenge}</a>}
      <label className="grid gap-1">
        {text.token}
        <input className="control focus-ring min-w-0" name="token" dir="ltr" autoComplete="off"
          maxLength={1024} disabled={busy} required />
      </label>
      <button type="submit" className="control focus-ring justify-self-start" disabled={busy}>{text.check}</button>
    </form>}
    {error && <p role="alert">{text[error]}</p>}
  </section>;
}
