"use client";

import { localeCookie, type Locale } from "@bita/ui";
import { useRef, useState, type FormEvent } from "react";
import type { PatientAccount } from "../../patient-session";

export function PatientSettings({ locale, account }: { locale: Locale; account: PatientAccount }) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);
  const [version, setVersion] = useState(account.version);
  const intent = useRef<{ body: string; key: string } | null>(null);
  const fa = locale === "fa";
  const canEdit = account.capabilities.includes("patient.update.self");

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const values = new FormData(event.currentTarget);
    const language = values.get("locale") === "en" ? "en" : "fa";
    const body = JSON.stringify({
      version, first_name: values.get("first_name"), last_name: values.get("last_name"),
      has_booklet: values.has("has_booklet"), notifications_enabled: values.has("notifications_enabled"), locale: language,
    });
    if (intent.current?.body !== body) intent.current = { body, key: crypto.randomUUID() };
    setBusy(true);
    setSaved(false);
    setError("");
    try {
      const response = await fetch("/api/v1/patient/me", {
        method: "PATCH",
        headers: {
          "Content-Type": "application/json", "X-CSRF-Token": account.csrf_token, "Idempotency-Key": intent.current.key,
        },
        body,
      });
      if (response.status === 409) {
        setError(fa ? "پروفایل تغییر کرده است. صفحه را تازه‌سازی کنید." : "Your profile changed. Reload this page and try again.");
        return;
      }
      if (!response.ok) {
        setError(fa ? "تنظیمات ذخیره نشد." : "Settings could not be saved.");
        return;
      }
      const result = await response.json() as { version: number };
      intent.current = null;
      setVersion(result.version);
      const secure = window.location.protocol === "https:" ? "; Secure" : "";
      document.cookie = `${localeCookie}=${language}; Path=/; Max-Age=31536000; SameSite=Lax${secure}`;
      if (language !== locale) window.location.assign(`/${language}/portal/settings`);
      else setSaved(true);
    } catch {
      setError(fa ? "ارتباط برقرار نشد." : "Connection failed.");
    } finally {
      setBusy(false);
    }
  }

  async function signOut() {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      const response = await fetch("/api/v1/patient/session", {
        method: "DELETE", headers: { "X-CSRF-Token": account.csrf_token },
      });
      if (response.ok || response.status === 401) {
        window.location.assign(`/${locale}/portal/login`);
        return;
      }
      setError(fa ? "خروج انجام نشد." : "Unable to sign out.");
    } catch {
      setError(fa ? "ارتباط برقرار نشد." : "Connection failed.");
    } finally {
      setBusy(false);
    }
  }

  return <>
    {canEdit ? <form method="post" className="grid max-w-lg gap-4" onSubmit={save} aria-busy={busy}>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="grid min-w-0 gap-1">{fa ? "نام" : "First name"}
          <input className="control focus-ring w-full text-start" name="first_name" defaultValue={account.first_name} maxLength={80} required />
        </label>
        <label className="grid min-w-0 gap-1">{fa ? "نام خانوادگی" : "Last name"}
          <input className="control focus-ring w-full text-start" name="last_name" defaultValue={account.last_name} maxLength={80} required />
        </label>
      </div>
      <label className="flex min-h-11 items-center gap-2">
        <input type="checkbox" className="focus-ring" name="has_booklet" defaultChecked={account.has_booklet} />
        {fa ? "دفترچه بیمه دارم" : "I have an insurance booklet"}
      </label>
      <label className="flex min-h-11 items-center gap-2">
        <input type="checkbox" className="focus-ring" name="notifications_enabled" defaultChecked={account.notifications_enabled} />
        {fa ? "اعلان‌های اختیاری" : "Optional notifications"}
      </label>
      <div className="grid gap-1">
        <label htmlFor="patient-locale">{fa ? "زبان" : "Language"}</label>
        <select className="control focus-ring w-full" id="patient-locale" name="locale" defaultValue={account.locale}>
          <option value="fa">فارسی</option>
          <option value="en">English</option>
        </select>
      </div>
      <button className="control focus-ring justify-self-start font-semibold" type="submit" disabled={busy}>
        {fa ? "ذخیره تنظیمات" : "Save settings"}
      </button>
    </form> : <p>{account.first_name} {account.last_name}</p>}
    {error && <p role="alert">{error}</p>}
    {saved && <p role="status">{fa ? "تنظیمات ذخیره شد." : "Settings saved."}</p>}
    <button className="control focus-ring" type="button" disabled={busy} onClick={() => void signOut()}>
      {fa ? "خروج از نشست" : "Sign out"}
    </button>
  </>;
}
