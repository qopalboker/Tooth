"use client";

import type { Locale } from "@bita/ui";
import { useRouter } from "next/navigation";
import { useState, type FormEvent } from "react";
import { staffRoleName, type StaffRole } from "./staff-screen";

type Account = { id: string; username: string; role: StaffRole; enabled: boolean; display_name?: string; profile_complete: boolean };
export type StaffAccountPage = { items: Account[]; next_after?: string };

type Filters = { staff_role: string; staff_status: string; staff_profile: string };

const roles: StaffRole[] = ["doctor", "assistant", "secretary", "superadmin"];
const input = "control focus-ring min-w-0 w-full text-start";

export function StaffAccounts({ locale, page, actor, csrf, query, filters }: {
  locale: Locale; page: StaffAccountPage; actor: string; csrf: string; query: string; filters: Filters;
}) {
  const fa = locale === "fa";
  const router = useRouter();
  const [role, setRole] = useState<StaffRole>("assistant");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<{ success: boolean; text: string }>();
  const [confirmDisable, setConfirmDisable] = useState("");
  const path = `/${locale}/settings`;
  const endpoint = "/api/v1/staff/accounts";
  const password = fa ? "رمز عبور تازه" : "New password";

  async function save(form: HTMLFormElement | null, body: object, account?: Account) {
    if (busy) return;
    setBusy(true);
    setMessage(undefined);
    try {
      const response = await fetch(account ? `${endpoint}/${account.id}` : endpoint, {
        method: account ? "PATCH" : "POST",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
        body: JSON.stringify(body),
      });
      if (!response.ok) {
        const conflict = response.status === 409;
        throw new Error(conflict
          ? (fa ? "عملیات با وضعیت فعلی حساب سازگار نیست یا نام کاربری تکراری است." : "Check the account status or choose a different username.")
          : (fa ? "ذخیره حساب تأیید نشد." : "The account update could not be confirmed."));
      }
      if (!account || "password" in body) form?.reset();
      setConfirmDisable("");
      setMessage({ success: true, text: fa ? "حساب به‌روز شد." : "Account updated." });
      router.refresh();
    } catch (reason) {
      setMessage({ success: false, text: reason instanceof Error ? reason.message :
        (fa ? "ذخیره حساب تأیید نشد." : "The account update could not be confirmed.") });
    } finally {
      setBusy(false);
    }
  }

  function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    void save(form, {
      role, username: data.get("username"), password: data.get("password"),
      ...(role === "doctor" ? { doctor_display_name: data.get("doctor_display_name") } : {}),
    });
  }

  return <section className="grid gap-3" aria-labelledby="staff-accounts-heading">
    <h2 className="text-xl font-semibold" id="staff-accounts-heading">{fa ? "حساب کارکنان" : "Staff accounts"}</h2>
    <form className="flex flex-wrap items-end gap-2" role="search" action={path}>
      <label className="grid min-w-0 gap-1">
        {fa ? "نام کاربری یا نام نمایشی" : "Username or display name"}
        <input className={input} name="staff_q" type="search" maxLength={120} defaultValue={query} />
      </label>
      <label className="grid min-w-0 gap-1">
        {fa ? "نقش" : "Role"}
        <select className={input} name="staff_role" defaultValue={filters.staff_role}>
          <option value="">{fa ? "همه نقش‌ها" : "All roles"}</option>
          {roles.map((item) => <option key={item} value={item}>{staffRoleName(locale, item)}</option>)}
        </select>
      </label>
      <label className="grid min-w-0 gap-1">
        {fa ? "وضعیت حساب" : "Account status"}
        <select className={input} name="staff_status" defaultValue={filters.staff_status}>
          <option value="">{fa ? "همه حساب‌ها" : "All accounts"}</option>
          <option value="active">{fa ? "فعال" : "Active"}</option>
          <option value="inactive">{fa ? "غیرفعال" : "Inactive"}</option>
        </select>
      </label>
      <label className="grid min-w-0 gap-1">
        {fa ? "وضعیت پروفایل" : "Profile status"}
        <select className={input} name="staff_profile" defaultValue={filters.staff_profile}>
          <option value="">{fa ? "همه پروفایل‌ها" : "All profiles"}</option>
          <option value="complete">{fa ? "تکمیل‌شده" : "Complete"}</option>
          <option value="incomplete">{fa ? "ناقص" : "Incomplete"}</option>
        </select>
      </label>
      <button className="control focus-ring">{fa ? "جست‌وجو" : "Search"}</button>
    </form>
    <details className="rounded-lg border border-border p-3">
      <summary className="focus-ring cursor-pointer font-semibold">{fa ? "ساخت حساب" : "Create account"}</summary>
      <form className="mt-3 grid gap-2 sm:grid-cols-2" method="post" onSubmit={create} autoComplete="off">
        <label className="grid min-w-0 gap-1">
          {fa ? "نام کاربری" : "Username"}
          <input className={input} dir="ltr" name="username" pattern="[A-Za-z0-9._\-]{3,48}" required />
        </label>
        <label className="grid min-w-0 gap-1">
          {fa ? "نقش" : "Role"}
          <select className={input} value={role} onChange={(event) => setRole(event.target.value as StaffRole)}>
            {roles.map((item) => <option key={item} value={item}>{staffRoleName(locale, item)}</option>)}
          </select>
        </label>
        {role === "doctor" && <label className="grid min-w-0 gap-1">
          {fa ? "نام نمایشی پزشک" : "Doctor display name"}
          <input className={input} name="doctor_display_name" maxLength={120} />
        </label>}
        <label className="grid min-w-0 gap-1">
          {password}
          <input className={input} name="password" type="password" required minLength={12} maxLength={256} autoComplete="new-password" />
        </label>
        <button className="control focus-ring justify-self-start" disabled={busy}>{fa ? "ایجاد حساب" : "Add account"}</button>
      </form>
    </details>
    {message && <p role={message.success ? "status" : "alert"}>{message.text}</p>}
    {page.items.length === 0 && <p>{fa ? "حسابی پیدا نشد." : "No accounts found."}</p>}
    <ul className="grid gap-2">
      {page.items.map((account) => <li key={account.id} className="grid gap-2 rounded-lg border border-border p-3">
        <p className="break-all font-semibold"><bdi>{account.username}</bdi></p>
        <p>{staffRoleName(locale, account.role)} · {account.enabled ? (fa ? "فعال" : "Active") : (fa ? "غیرفعال" : "Inactive")}</p>
        {account.display_name && <p className="break-words"><bdi>{account.display_name}</bdi></p>}
        <p>{account.profile_complete ? (fa ? "پروفایل تکمیل‌شده" : "Profile complete") : (fa ? "پروفایل ناقص" : "Profile incomplete")}</p>
        <details>
          <summary className="focus-ring cursor-pointer">{fa ? "ویرایش نام کاربری و نقش" : "Edit username and role"}</summary>
          <form key={`${account.username}:${account.role}`} className="mt-2 flex flex-wrap items-end gap-2" method="post" onSubmit={(event) => {
            event.preventDefault();
            const data = new FormData(event.currentTarget);
            void save(null, { username: data.get("username"), ...(account.id === actor ? {} : { role: data.get("role") }) }, account);
          }}>
            <label className="grid min-w-0 gap-1">
              {fa ? "نام کاربری" : "Username"}
              <input className={input} name="username" dir="ltr" defaultValue={account.username} pattern="[A-Za-z0-9._\-]{3,48}" required />
            </label>
            {account.id !== actor && <label className="grid min-w-0 gap-1">
              {fa ? "نقش" : "Role"}
              <select className={input} name="role" defaultValue={account.role}>
                {roles.map((item) => <option key={item} value={item}>{staffRoleName(locale, item)}</option>)}
              </select>
            </label>}
            <button className="control focus-ring" disabled={busy}>{fa ? "ذخیره تغییرات" : "Save changes"}</button>
          </form>
        </details>
        <details>
          <summary className="focus-ring cursor-pointer">{fa ? "تنظیم رمز تازه" : "Set a new password"}</summary>
          <form className="mt-2 flex flex-wrap items-end gap-2" method="post" onSubmit={(event) => {
            event.preventDefault();
            const form = event.currentTarget;
            void save(form, { password: new FormData(form).get("password") }, account);
          }}>
            <label className="grid min-w-0 gap-1">
              {password}
              <input className={input} name="password" type="password" autoComplete="new-password" minLength={12} maxLength={256} required />
            </label>
            <button className="control focus-ring" disabled={busy}>{fa ? "ذخیره رمز" : "Save password"}</button>
          </form>
        </details>
        {!account.enabled && <button className="control focus-ring justify-self-start" disabled={busy}
          onClick={() => void save(null, { enabled: true }, account)}>{fa ? "فعال‌سازی" : "Activate"}</button>}
        {account.enabled && account.id !== actor && (confirmDisable === account.id
          ? <div className="flex flex-wrap items-center gap-2">
            <p>{fa ? "نشست‌های این کارمند پایان می‌یابد." : "This will end the staff member’s sessions."}</p>
            <button className="control focus-ring" disabled={busy} onClick={() => void save(null, { enabled: false }, account)}>
              {fa ? "تأیید غیرفعال‌سازی" : "Confirm deactivation"}
            </button>
            <button className="control focus-ring" disabled={busy} onClick={() => setConfirmDisable("")}>{fa ? "انصراف" : "Cancel"}</button>
          </div>
          : <button className="control focus-ring justify-self-start" disabled={busy} onClick={() => setConfirmDisable(account.id)}>
            {fa ? "غیرفعال‌سازی" : "Deactivate"}
          </button>)}
      </li>)}
    </ul>
    {page.next_after && <a className="focus-ring justify-self-start underline" href={`${path}?${new URLSearchParams({
      ...filters, staff_q: query, staff_after: page.next_after,
    })}`}>{fa ? "صفحه بعد" : "Next page"}</a>}
  </section>;
}
