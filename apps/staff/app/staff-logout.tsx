"use client";

import type { Locale } from "@bita/ui";
import { useState } from "react";

export function StaffLogout({ locale, csrf }: { locale: Locale; csrf: string }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(false);
  const fa = locale === "fa";

  async function signOut() {
    setBusy(true);
    setError(false);
    try {
      const response = await fetch("/api/v1/staff/session", {
        method: "DELETE", headers: { "X-CSRF-Token": csrf },
      });
      if (response.ok || response.status === 401) {
        window.location.assign(`/${locale}/login`);
        return;
      }
      setError(true);
    } catch {
      setError(true);
    } finally {
      setBusy(false);
    }
  }

  return <>
    <button className="control focus-ring" type="button" disabled={busy} onClick={() => void signOut()}>
      {fa ? "خروج از نشست" : "Sign out"}
    </button>
    {error && <p role="alert">{fa ? "خروج انجام نشد." : "Unable to sign out."}</p>}
  </>;
}
