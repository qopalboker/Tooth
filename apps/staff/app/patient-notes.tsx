"use client";

import type { Locale } from "@bita/ui";
import { useRef, useState, type FormEvent } from "react";

type Note = { id: string; author_username: string; text: string; created_at: string; version: number };
export type PatientNotePage = { items: Note[]; next_cursor?: string };

export function PatientNotes({ locale, id, csrf, initial, canCreate, canManage }: {
  locale: Locale; id: string; csrf: string; initial: PatientNotePage; canCreate: boolean; canManage: boolean;
}) {
  const [page, setPage] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [editing, setEditing] = useState<string | null>(null);
  const intent = useRef<{ signature: string; key: string } | null>(null);
  const fa = locale === "fa";
  const path = `/api/v1/staff/patients/${id}/notes`;
  const format = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    timeZone: "Asia/Tehran", dateStyle: "medium", timeStyle: "short",
  });

  function idempotencyKey(signature: string) {
    if (intent.current?.signature !== signature) intent.current = { signature, key: crypto.randomUUID() };
    return intent.current.key;
  }

  function changeError(status: number, fallback: string) {
    setError(status === 409 || status === 404
      ? (fa ? "کامنت تغییر کرده است. صفحه را دوباره بارگیری کنید." : "The note has changed. Reload the page.")
      : fallback);
  }

  async function saveNote(event: FormEvent<HTMLFormElement>, current?: Note) {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const text = String(new FormData(form).get("text") ?? "").trim();
    if (!text) {
      setError(fa ? "متن کامنت را وارد کنید." : "Enter a note.");
      return;
    }
    const body = JSON.stringify({ text, version: current?.version });
    const key = idempotencyKey(JSON.stringify(["save", current?.id, body]));
    setBusy(true);
    setError("");
    try {
      const response = await fetch(current ? `${path}/${current.id}` : path, {
        method: current ? "PATCH" : "POST",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": key },
        body,
      });
      if (!response.ok) {
        const message = fa ? "کامنت ذخیره نشد." : "The note could not be saved.";
        if (current) changeError(response.status, message);
        else setError(message);
        return;
      }
      const note = await response.json() as Note;
      setPage((previous) => ({
        ...previous, items: current
          ? previous.items.map((item) => item.id === note.id ? note : item)
          : [note, ...previous.items.filter((item) => item.id !== note.id)],
      }));
      intent.current = null;
      if (current) setEditing(null);
      else form.reset();
    } catch {
      setError(fa ? "ارتباط برقرار نشد." : "Connection failed.");
    } finally {
      setBusy(false);
    }
  }

  async function deleteNote(note: Note) {
    if (busy || !window.confirm(fa ? "این کامنت حذف شود؟" : "Delete this note?")) return;
    const key = idempotencyKey(JSON.stringify(["delete", note.id, note.version]));
    setBusy(true);
    setError("");
    try {
      const response = await fetch(`${path}/${note.id}`, {
        method: "DELETE",
        headers: { "X-CSRF-Token": csrf, "Idempotency-Key": key, "If-Match": `"${note.version}"` },
      });
      if (!response.ok) {
        changeError(response.status, fa ? "کامنت حذف نشد." : "The note could not be deleted.");
        return;
      }
      setPage((previous) => ({ ...previous, items: previous.items.filter((item) => item.id !== note.id) }));
      intent.current = null;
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
    {canCreate && <form method="post" className="grid gap-2" onSubmit={(event) => void saveNote(event)}>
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
        {canManage && editing === note.id ? <form method="post" className="grid gap-2" onSubmit={(event) => void saveNote(event, note)}>
          <label className="grid gap-1">{fa ? "متن ویرایش‌شده" : "Edited note text"}
            <textarea className="focus-ring min-h-24 rounded-lg border border-border p-3" name="text" dir="auto"
              maxLength={4000} defaultValue={note.text} required />
          </label>
          <div className="flex flex-wrap gap-2">
            <button className="control focus-ring font-semibold" type="submit" disabled={busy}>
              {fa ? "ذخیره تغییرات" : "Save changes"}
            </button>
            <button className="control focus-ring" type="button" disabled={busy} onClick={() => setEditing(null)}>
              {fa ? "انصراف" : "Cancel"}
            </button>
          </div>
        </form> : <>
          <p dir="auto" className="whitespace-pre-wrap [overflow-wrap:anywhere]">{note.text}</p>
          {canManage && <div className="flex flex-wrap gap-2">
            <button className="control focus-ring" type="button" disabled={busy || editing !== null}
              onClick={() => { setError(""); setEditing(note.id); }}>{fa ? "ویرایش کامنت" : "Edit note"}</button>
            <button className="control focus-ring" type="button" disabled={busy || editing !== null}
              onClick={() => void deleteNote(note)}>{fa ? "حذف کامنت" : "Delete note"}</button>
          </div>}
        </>}
      </li>)}
    </ul>
    {page.next_cursor && <button className="control focus-ring justify-self-start" type="button" disabled={busy}
      onClick={() => void loadMore()}>{fa ? "کامنت‌های بیشتر" : "More notes"}</button>}
  </section>;
}
