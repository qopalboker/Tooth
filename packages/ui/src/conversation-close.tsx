"use client";

import { useRef, useState } from "react";
import type { Locale } from "./locale";

export function ConversationClose({ locale, realm, id, version, csrf, onChange }: {
  locale: Locale; realm: "patient" | "staff"; id: string; version: number; csrf: string;
  onChange: (version: number) => void;
}) {
  const fa = locale === "fa";
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const key = useRef("");

  async function close() {
    if (pending) return;
    key.current ||= crypto.randomUUID();
    setPending(true);
    setError("");
    try {
      const response = await fetch(`/api/v1/${realm}/conversations/${id}/close`, {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": key.current },
        body: JSON.stringify({ version }),
      });
      if (response.status === 409) {
        setError(fa ? "وضعیت گفتگو تغییر کرده است. صفحه را دوباره بار کنید." : "The conversation has changed. Reload this page.");
        return;
      }
      if (!response.ok) throw new Error("Close failed");
      onChange(((await response.json()) as { version: number }).version);
    } catch {
      setError(fa ? "بستن گفتگو ناموفق بود. دوباره تلاش کنید." : "Could not close the conversation. Try again.");
    } finally {
      setPending(false);
    }
  }

  return <div className="space-y-2">
    <button className="control focus-ring" disabled={pending} onClick={() => void close()}>
      {fa ? "بستن گفتگو" : "Close conversation"}
    </button>
    {error && <p role="alert">{error}</p>}
  </div>;
}
