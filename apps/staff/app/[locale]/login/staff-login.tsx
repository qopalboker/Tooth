"use client";

import type { Locale } from "@bita/ui";
import { useState, type FormEvent } from "react";

export function StaffLogin({ locale }: { locale: Locale }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const fa = locale === "fa";

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const values = new FormData(form);
    setBusy(true);
    setError("");
    try {
      const response = await fetch("/api/v1/staff/session", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ username: values.get("username"), password: values.get("password") }),
      });
      if (response.ok) {
        window.location.assign(`/${locale}`);
        return;
      }
      if (response.status === 401) {
        setError(fa ? "نام کاربری یا رمز عبور درست نیست." : "Check your username and password.");
      } else if (response.status === 429) {
        setError(fa ? "تعداد تلاش‌ها زیاد است. کمی بعد دوباره امتحان کنید." : "Too many attempts. Try again later.");
      } else {
        setError(fa ? "ورود در دسترس نیست. دوباره تلاش کنید." : "Sign-in is unavailable. Try again.");
      }
    } catch {
      setError(fa ? "ارتباط برقرار نشد. دوباره تلاش کنید." : "Connection failed. Try again.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <form method="post" className="grid gap-4" onSubmit={submit} aria-busy={busy}>
      <label className="grid gap-1">
        <span>{fa ? "نام کاربری" : "Username"}</span>
        <input className="control focus-ring text-start" name="username" dir="ltr" autoComplete="username" maxLength={48} required />
      </label>
      <label className="grid gap-1">
        <span>{fa ? "رمز عبور" : "Password"}</span>
        <input className="control focus-ring text-start" name="password" dir="ltr" type="password" autoComplete="current-password" maxLength={256} required />
      </label>
      {error && <p role="alert">{error}</p>}
      <button className="control focus-ring font-semibold" type="submit" disabled={busy}>
        {busy ? (fa ? "در حال ورود…" : "Signing in…") : (fa ? "ورود" : "Sign in")}
      </button>
    </form>
  );
}
