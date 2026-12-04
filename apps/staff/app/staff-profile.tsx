"use client";

import type { Locale } from "@bita/ui";
import { useState, type FormEvent } from "react";
import type { StaffAccount } from "./staff-session";

export type StaffProfile = {
  first_name: string;
  last_name: string;
  display_name: string;
  contact_email: string;
  specialty: string;
  profile_complete: boolean;
};

const input = "control focus-ring min-w-0 w-full text-start";

export function StaffProfileForm({ locale, account, initial, onboarding = false }: {
  locale: Locale; account: StaffAccount; initial: StaffProfile; onboarding?: boolean;
}) {
  const fa = locale === "fa";
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState({ success: true, text: "" });
  const [complete, setComplete] = useState(initial.profile_complete);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const finish = (event.nativeEvent as SubmitEvent).submitter?.getAttribute("value") !== "draft";
    const data = Object.fromEntries(new FormData(event.currentTarget).entries());
    setBusy(true);
    setFeedback({ success: true, text: "" });
    try {
      const result = await fetch("/api/v1/staff/profile", {
        method: "PUT",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": account.csrf_token },
        body: JSON.stringify({ ...data, finish }),
      });
      if (result.status === 401) {
        window.location.assign(`/${locale}/login`);
        return;
      }
      if (!result.ok) throw new Error(result.status === 422
        ? (fa ? "مشخصات و فیلدهای الزامی را بررسی کنید." : "Check the profile fields and fill in the required information.")
        : (fa ? "ذخیره پروفایل ممکن نشد." : "Your profile could not be saved."));
      const profile = await result.json() as StaffProfile;
      if (onboarding && profile.profile_complete && finish) {
        window.location.assign(`/${locale}`);
        return;
      }
      setComplete(profile.profile_complete);
      setFeedback({ success: true, text: fa ? "پروفایل ذخیره شد." : "Profile saved." });
    } catch (error) {
      setFeedback({ success: false, text: error instanceof Error ? error.message : (fa ? "ذخیره پروفایل ممکن نشد." : "Your profile could not be saved.") });
    } finally {
      setBusy(false);
    }
  }

  return <form className="grid gap-3" method="post" onSubmit={submit} aria-busy={busy}>
    {!onboarding && <p role="status">{complete ? (fa ? "پروفایل تکمیل‌شده" : "Profile complete") : (fa ? "پروفایل ناقص" : "Profile incomplete")}</p>}
    <div className="grid gap-3 sm:grid-cols-2">
      <label className="grid min-w-0 gap-1">
        {fa ? "نام داخلی" : "Internal first name"}
        <input className={input} name="first_name" defaultValue={initial.first_name} maxLength={80} required />
      </label>
      <label className="grid min-w-0 gap-1">
        {fa ? "نام خانوادگی داخلی" : "Internal last name"}
        <input className={input} name="last_name" defaultValue={initial.last_name} maxLength={80} required />
      </label>
      <label className="grid min-w-0 gap-1">
        {fa ? "نام نمایشی برای بیمار" : "Display name for patients"}
        <input className={input} name="display_name" defaultValue={initial.display_name} maxLength={120} required={account.role !== "superadmin"} />
      </label>
      <label className="grid min-w-0 gap-1">
        {fa ? "ایمیل تماس کاری" : "Work contact email"}
        <input className={input} name="contact_email" type="email" dir="ltr" defaultValue={initial.contact_email} maxLength={254} required />
      </label>
      {account.role === "doctor" && <label className="grid min-w-0 gap-1 sm:col-span-2">
        {fa ? "تخصص حرفه‌ای" : "Specialty"}
        <input className={input} name="specialty" defaultValue={initial.specialty} maxLength={120} required />
      </label>}
    </div>
    {feedback.text && <p role={feedback.success ? "status" : "alert"}>{feedback.text}</p>}
    <div className="flex flex-wrap gap-2">
      <button className="control focus-ring" disabled={busy}>{onboarding
        ? (fa ? "ذخیره و ورود به داشبورد" : "Save and open dashboard")
        : (fa ? "ذخیره پروفایل" : "Save profile")}</button>
      {onboarding && !complete && <button className="control focus-ring" value="draft" formNoValidate disabled={busy}>
        {fa ? "ذخیره برای ادامه بعدی" : "Save for later"}
      </button>}
    </div>
  </form>;
}

export function StaffPasswordForm({ locale, csrf }: { locale: Locale; csrf: string }) {
  const fa = locale === "fa";
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const { current_password, new_password, confirmation } = Object.fromEntries(new FormData(form).entries());
    if (new_password !== confirmation) {
      setError(fa ? "تکرار رمز تازه با آن یکسان نیست." : "The new passwords do not match.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const result = await fetch("/api/v1/staff/password", {
        method: "PUT",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
        body: JSON.stringify({ current_password, new_password }),
      });
      if (result.ok || result.status === 401) {
        window.location.assign(result.ok ? `/${locale}` : `/${locale}/login`);
      } else {
        setError(result.status === 422
          ? (fa ? "رمز فعلی یا رمز تازه را بررسی کنید." : "Check the current password and choose a different new password.")
          : (fa ? "تغییر رمز ممکن نشد. کمی بعد دوباره تلاش کنید." : "The password change failed. Try again shortly."));
      }
    } catch {
      setError(fa ? "ارتباط برقرار نشد." : "Connection failed.");
    } finally {
      setBusy(false);
    }
  }

  return <form className="grid gap-3" method="post" onSubmit={submit} aria-busy={busy}>
    <p>{fa ? "برای ادامه، یک رمز تازه با حداقل ۱۲ کاراکتر انتخاب کنید." : "Choose a new password with at least 12 characters to continue."}</p>
    <label className="grid gap-1">
      {fa ? "رمز فعلی" : "Current password"}
      <input className={input} name="current_password" type="password" autoComplete="current-password" maxLength={256} required />
    </label>
    <label className="grid gap-1">
      {fa ? "رمز تازه" : "New password"}
      <input className={input} name="new_password" type="password" autoComplete="new-password" minLength={12} maxLength={256} required />
    </label>
    <label className="grid gap-1">
      {fa ? "تکرار رمز تازه" : "Confirm new password"}
      <input className={input} name="confirmation" type="password" autoComplete="new-password" minLength={12} maxLength={256} required />
    </label>
    {error && <p role="alert">{error}</p>}
    <button className="control focus-ring" disabled={busy}>{fa ? "تغییر رمز و ادامه" : "Change password and continue"}</button>
  </form>;
}
