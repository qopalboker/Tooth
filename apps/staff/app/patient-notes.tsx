"use client";

import type { Locale } from "@bita/ui";
import { useRef, useState, type FormEvent } from "react";

type Note = { id: string; author_username: string; text: string; created_at: string };
export type PatientNotePage = { items: Note[]; next_cursor?: string };

export function PatientNotes({ locale, id, csrf, initial, canCreate }: {
  locale: Locale; id: string; csrf: string; initial: PatientNotePage; canCreate: boolean;
}) {
  const [page, setPage] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const intent = useRef<{ text: string; key: string } | null>(null);
  const fa = locale === "fa";
  const path = `/api/v1/staff/patients/${id}/notes`;
  const format = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    timeZone: "Asia/Tehran", dateStyle: "medium", timeStyle: "short",
  });

  async function addNote(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const text = String(new FormData(form).get("text") ?? "").trim();
    if (!text) {
      setError(fa ? "متن کامنت را وارد کنید." : "Enter a note.");
      return;
    }
    if (intent.current?.text !== text) intent.current = { text, key: crypto.randomUUID() };
    setBusy(true);
    setError("");
    try {
      const response = await fetch(path, {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": intent.current.key },
        body: JSON.stringify({ text }),
      });
      if (!response.ok) {
        setError(fa ? "کامنت ثبت نشد." : "The note could not be saved.");
        return;
      }
      const note = await response.json() as Note;
      setPage((previous) => ({
        ...previous, items: [note, ...previous.items.filter((item) => item.id !== note.id)],
      }));
      intent.current = null;
      form.reset();
    } catch {
      setError(fa ? "ارتباط برقرار نشد." : "Connection failed.");
    } finally {
      setBusy(false);
    }
  }

  async function loadMore() {
    if (busy || !page.next_cursor) return;
    setBusy(true);
    setError("");
    try {
      const response = await fetch(`${path}?cursor=${encodeURIComponent(page.next_cursor)}`, { cache: "no-store" });
      if (!response.ok) throw new Error("Unable to load notes");
      const next = await response.json() as PatientNotePage;
      setPage((previous) => ({ items: [...previous.items, ...next.items], next_cursor: next.next_cursor }));
    } catch {
      setError(fa ? "کامنت‌ها بارگیری نشدند." : "The notes could not be loaded.");
    } finally {
      setBusy(false);
    }
  }

  return <section className="grid gap-3" aria-labelledby="patient-notes-heading" aria-busy={busy}>
    <h2 className="text-xl font-semibold" id="patient-notes-heading">{fa ? "کامنت‌های داخلی" : "Internal notes"}</h2>
    {canCreate && <form method="post" className="grid gap-2" onSubmit={addNote}>
      <label className="grid gap-1">{fa ? "متن کامنت" : "Note text"}
        <textarea className="focus-ring min-h-24 rounded-lg border border-border p-3" name="text" dir="auto" maxLength={4000} required />
      </label>
      <button className="control focus-ring justify-self-start font-semibold" type="submit" disabled={busy}>
        {fa ? "ثبت کامنت" : "Add note"}
      </button>
    </form>}
    {error && <p role="alert">{error}</p>}
    {page.items.length === 0 && <p>{fa ? "کامنتی ثبت نشده است." : "No internal notes yet."}</p>}
    <ul className="divide-y divide-border">
      {page.items.map((note) => <li className="grid gap-1 py-3" key={note.id}>
        <div className="flex flex-wrap justify-between gap-2">
          <bdi className="font-semibold">{note.author_username}</bdi>
          <time dateTime={note.created_at}>{format.format(new Date(note.created_at))}</time>
        </div>
        <p dir="auto" className="whitespace-pre-wrap [overflow-wrap:anywhere]">{note.text}</p>
      </li>)}
    </ul>
    {page.next_cursor && <button className="control focus-ring justify-self-start" type="button" disabled={busy}
      onClick={() => void loadMore()}>{fa ? "کامنت‌های بیشتر" : "More notes"}</button>}
  </section>;
}
