"use client";

import { useEffect, useState } from "react";
import type { Locale } from "./locale";

type Attachment = { id: string; conversation_id?: string; filename: string; content_type: string };

export function PrivateAttachments({ locale, realm, scope }: {
  locale: Locale; realm: "patient" | "staff"; scope: { conversationID: string } | { patientID: string };
}) {
  const fa = locale === "fa";
  const [files, setFiles] = useState<Attachment[]>([]);
  const [error, setError] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [cursor, setCursor] = useState("");
  const [next, setNext] = useState("");
  const [loading, setLoading] = useState(true);
  const base = `/api/v1/${realm}`;
  const record = "patientID" in scope;
  const path = record ? `patients/${scope.patientID}` : `conversations/${scope.conversationID}`;

  useEffect(() => {
    const controller = new AbortController();
    fetch(`${base}/${path}/attachments?cursor=${encodeURIComponent(cursor)}`, { cache: "no-store", signal: controller.signal })
      .then(async (response) => {
        if (!response.ok) throw new Error("Could not load attachments");
        const data = (await response.json()) as { items: Attachment[]; next_cursor?: string };
        if (!controller.signal.aborted) {
          setFiles((current) => cursor ? [...current, ...data.items] : data.items);
          setNext(data.next_cursor ?? "");
        }
      }).catch(() => {
        if (!controller.signal.aborted) setError(true);
      }).finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [attempt, base, cursor, path]);

  if (error) return <div role="alert" className="space-y-2">
    <p>{fa ? "دریافت پیوست‌ها ناموفق بود." : "Could not load attachments."}</p>
    <button className="control focus-ring" onClick={() => { setError(false); setAttempt(attempt + 1); }}>
      {fa ? "تلاش دوباره" : "Try again"}
    </button>
  </div>;
  if (!files.length) return null;
  return <section className="space-y-2">
    <h3 className="font-semibold">{record
      ? (fa ? "فایل‌های پرونده" : "Patient files")
      : (fa ? "پیوست‌های مشاوره" : "Consultation attachments")}</h3>
    <ul className="grid gap-3 sm:grid-cols-2">{files.map((file) => {
      const url = `${base}/attachments/${file.id}/content`;
      return <li className="space-y-2 rounded-lg border border-border p-3" key={file.id}>
        {!record && file.content_type.startsWith("image/") &&
          <img src={url} alt="" loading="lazy" decoding="async" className="max-h-44 w-full object-contain" />}
        {!record && file.content_type.startsWith("video/") &&
          <video src={url} controls preload="metadata" className="max-h-56 w-full" />}
        <a className="focus-ring block break-all underline" href={url} download={file.filename}><bdi>{file.filename}</bdi></a>
        {record && file.conversation_id && <a className="focus-ring block underline"
          href={`/${locale}/chat/${file.conversation_id}`}>{fa ? "باز کردن گفتگو" : "Open conversation"}</a>}
      </li>;
    })}</ul>
    {next && <button className="control focus-ring" disabled={loading}
      onClick={() => { setLoading(true); setCursor(next); }}>{fa ? "فایل‌های قبلی" : "Older files"}</button>}
  </section>;
}
