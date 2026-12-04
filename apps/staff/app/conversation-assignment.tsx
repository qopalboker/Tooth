"use client";

import type { Locale } from "@bita/ui";
import { useEffect, useRef, useState, type FormEvent } from "react";

type Assignee = { id: string; username: string; role: "doctor" | "assistant" | "secretary" };

const copy = {
  fa: {
    conversation: "شناسه گفتگو", assignee: "مسئول اصلی", choose: "انتخاب مسئول", save: "ثبت مسئول",
    saved: "مسئول ثبت شد.", failed: "ثبت مسئول ناموفق بود. دوباره تلاش کنید.",
    loadFailed: "فهرست مسئولان در دسترس نیست.", retry: "تلاش دوباره",
    doctor: "پزشک", assistant: "دستیار", secretary: "منشی",
  },
  en: {
    conversation: "Conversation ID", assignee: "Primary assignee", choose: "Select assignee", save: "Save assignee",
    saved: "Assignee saved.", failed: "Could not save the assignee. Try again.",
    loadFailed: "Could not load eligible assignees.", retry: "Try again",
    doctor: "Doctor", assistant: "Assistant", secretary: "Secretary",
  },
};

const endpoint = "/api/v1/staff/conversations";
const idPattern = "[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}";

export function ConversationAssignment({ locale, csrf, conversationID, assigneeID, onChange }: {
  locale: Locale; csrf: string; conversationID?: string; assigneeID?: string; onChange?: () => void;
}) {
  const text = copy[locale];
  const [targetID, setTargetID] = useState("");
  const [selectedID, setSelectedID] = useState("");
  const [items, setItems] = useState<Assignee[]>([]);
  const [loadFailed, setLoadFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<"saved" | "failed">();
  const pending = useRef<{ id: string; assignee: string; key: string } | null>(null);

  useEffect(() => {
    const request = new AbortController();
    fetch(`${endpoint}/assignees`, { cache: "no-store", signal: request.signal }).then(async (response) => {
      if (!response.ok) throw new Error("Assignees unavailable");
      const data = (await response.json()) as { items: Assignee[] };
      if (!request.signal.aborted) setItems(data.items);
    }).catch(() => {
      if (!request.signal.aborted) setLoadFailed(true);
    });
    return () => request.abort();
  }, [attempt]);

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy || !selectedID) return;
    const id = conversationID ?? targetID;
    if (pending.current?.id !== id || pending.current.assignee !== selectedID) {
      pending.current = { id, assignee: selectedID, key: crypto.randomUUID() };
    }
    setBusy(true);
    setResult(undefined);
    try {
      const response = await fetch(`${endpoint}/${encodeURIComponent(id)}/assignee`, {
        method: "PUT",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": pending.current.key },
        body: JSON.stringify({ assignee_id: selectedID }),
      });
      if (!response.ok) throw new Error("Assignment failed");
      pending.current = null;
      setSelectedID("");
      setResult("saved");
      onChange?.();
    } catch {
      setResult("failed");
    } finally {
      setBusy(false);
    }
  }

  return <form className="flex flex-wrap items-end gap-3" onSubmit={(event) => void save(event)}>
    {!conversationID && <label className="grid w-full max-w-md gap-1">{text.conversation}
      <input className="control focus-ring min-w-0" dir="ltr" required value={targetID} pattern={idPattern} disabled={busy}
        onChange={(event) => { setTargetID(event.target.value.trim()); setResult(undefined); }} />
    </label>}
    <label className="grid min-w-0 max-w-full grid-cols-[minmax(0,1fr)] gap-1">{text.assignee}
      <select className="control focus-ring w-full min-w-0" value={selectedID} required disabled={busy || !items.length}
        onChange={(event) => { setSelectedID(event.target.value); setResult(undefined); }}>
        <option value="">{text.choose}</option>
        {items.map((item) => <option key={item.id} value={item.id} disabled={item.id === assigneeID}>
          {item.username} · {text[item.role]}
        </option>)}
      </select>
    </label>
    <button className="control focus-ring" type="submit" disabled={busy || !selectedID}>{text.save}</button>
    {result && <p className="w-full" role={result === "failed" ? "alert" : "status"}>{text[result]}</p>}
    {loadFailed && <div role="alert" className="w-full space-y-1">
      <p>{text.loadFailed}</p>
      <button className="control focus-ring" type="button" onClick={() => {
        setLoadFailed(false); setAttempt((previous) => previous + 1);
      }}>{text.retry}</button>
    </div>}
  </form>;
}
