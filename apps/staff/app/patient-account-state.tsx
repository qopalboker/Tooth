"use client";

import type { Locale } from "@bita/ui";
import { useRef, useState } from "react";

export type AccountState = { id: string; blocked: boolean; account_version: number };

export function PatientAccountState({ locale, initial, csrf }: { locale: Locale; initial: AccountState; csrf: string }) {
  const [state, setState] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const key = useRef("");
  const fa = locale === "fa";

  async function change() {
    if (busy) return;
    if (!key.current) key.current = crypto.randomUUID();
    setBusy(true);
    setError("");
    try {
      const result = await fetch(`/api/v1/staff/patients/${state.id}/block-state`, {
        method: "PUT",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": key.current },
        body: JSON.stringify({ blocked: !state.blocked, version: state.account_version }),
      });
      if (result.status === 409) {
        setError(fa ? "وضعیت تغییر کرده است. صفحه را تازه‌سازی کنید." : "The account status changed. Reload this page.");
        return;
      }
      if (!result.ok) {
        setError(fa ? "تغییر وضعیت انجام نشد." : "The account status could not be changed.");
        return;
      }
      setState(await result.json() as AccountState);
      key.current = "";
    } catch {
      setError(fa ? "ارتباط برقرار نشد." : "Connection failed.");
    } finally {
      setBusy(false);
    }
  }

  return <section className="grid gap-2" aria-labelledby="account-state-heading">
    <h2 className="font-semibold" id="account-state-heading">{fa ? "وضعیت حساب بیمار" : "Patient account status"}</h2>
    <p role="status">{state.blocked ? (fa ? "مسدود" : "Blocked") : (fa ? "فعال" : "Active")}</p>
    <button className="control focus-ring justify-self-start" type="button" disabled={busy} onClick={() => void change()}>
      {state.blocked ? (fa ? "رفع مسدودی" : "Unblock account") : (fa ? "مسدودسازی" : "Block account")}
    </button>
    {error && <p role="alert">{error}</p>}
  </section>;
}
