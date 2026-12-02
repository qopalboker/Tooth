"use client";

import type { Locale } from "@bita/ui";
import { useRef, useState, type FormEvent } from "react";

export type Bank = { id: string; name: string; version: number };

export function BankDirectory({ locale, csrf, initial }: { locale: Locale; csrf: string; initial: Bank[] }) {
  const fa = locale === "fa";
  const [items, setItems] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const retry = useRef<{ request: string; key: string } | null>(null);

  async function save(event: FormEvent<HTMLFormElement>, bank?: Bank) {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const submitter = (event.nativeEvent as SubmitEvent).submitter;
    const archive = submitter instanceof HTMLButtonElement && submitter.value === "archive";
    const method = bank ? (archive ? "DELETE" : "PATCH") : "POST";
    const name = new FormData(form).get("name");
    const path = "/api/v1/staff/settings/banks" + (bank ? `/${bank.id}` : "");
    const body = JSON.stringify(archive ? { version: bank?.version } : { name, version: bank?.version });
    const request = method + path + body;
    if (retry.current?.request !== request) retry.current = { request, key: crypto.randomUUID() };
    setBusy(true);
    setError("");
    setStatus("");
    try {
      const response = await fetch(path, { method, body, headers: {
        "Content-Type": "application/json", "Idempotency-Key": retry.current.key, "X-CSRF-Token": csrf,
      } });
      if (!response.ok) throw new Error("Bank update could not be confirmed");
      const item: Bank = await response.json();
      setItems((previous) => archive ? previous.filter(({ id }) => id !== item.id) :
        [...previous.filter(({ id }) => id !== item.id), item].sort((a, b) => a.name.localeCompare(b.name, locale)));
      retry.current = null;
      if (!bank) form.reset();
      setStatus(fa ? "فهرست بانک‌ها به‌روز شد." : "The bank directory was updated.");
    } catch {
      setError(fa ? "ذخیره تأیید نشد. نام تکراری یا تغییر هم‌زمان را بررسی کنید."
        : "The update could not be confirmed. Check for duplicate names or simultaneous edits.");
    } finally {
      setBusy(false);
    }
  }

  return <section className="grid gap-3" aria-labelledby="banks-heading">
    <h2 className="text-xl font-semibold" id="banks-heading">{fa ? "فهرست بانک‌ها" : "Bank directory"}</h2>
    <form className="flex flex-wrap items-end gap-2" onSubmit={(event) => void save(event)}>
      <label className="grid min-w-0 gap-1">
        {fa ? "نام بانک جدید" : "New bank name"}
        <input className="control focus-ring min-w-0" name="name" maxLength={120} required disabled={busy} />
      </label>
      <button className="control focus-ring" type="submit" disabled={busy}>{fa ? "افزودن" : "Add bank"}</button>
    </form>
    {items.map((bank) => <form key={`${bank.id}:${bank.version}`} className="flex flex-wrap items-end gap-2"
      onSubmit={(event) => void save(event, bank)}>
      <label className="grid min-w-0 gap-1">
        {fa ? "نام بانک" : "Bank name"}
        <input className="control focus-ring min-w-0" name="name" defaultValue={bank.name}
          maxLength={120} required disabled={busy} />
      </label>
      <button className="control focus-ring" type="submit" disabled={busy}>{fa ? "ذخیره نام" : "Save name"}</button>
      <button className="control focus-ring" type="submit" value="archive" formNoValidate disabled={busy}>
        {fa ? "برداشتن از فهرست" : "Remove from list"}
      </button>
    </form>)}
    {error && <p role="alert">{error}</p>}
    {status && <p role="status">{status}</p>}
  </section>;
}
