"use client";

import { useEffect, useRef, useState } from "react";
import type { ChatRealm } from "./chat-live";
import { isVoice, VoicePlayer, VoiceRecorder } from "./chat-voice";
import type { Locale } from "./locale";

const maxFiles = 10;
const maxBytes = 50_000_000;
const mediaTypes = ["image/jpeg", "image/png", "image/gif", "image/webp", "image/avif", "video/mp4", "video/webm"];

export type ChatAttachment = { id: string; filename: string; content_type: string; byte_size: number; duration_ms?: number };
export type ChatDraftFile = { file: File; durationMs?: number };
type Selection = ChatDraftFile & { key: string; progress: number };
type UploadGrant = { upload_id: string; state: "pending" | "ready"; content_url: string };
type UploadError = "count" | "size" | "format" | "duration" | "failed";

const copy = {
  fa: {
    select: "پیوست تصویر یا ویدئو", remove: "حذف پیوست", count: "هر پیام حداکثر ۱۰ پیوست دارد.",
    size: "حجم هر فایل باید حداکثر ۵۰ مگابایت و بیشتر از صفر باشد.",
    format: "نوع فایل پشتیبانی نمی‌شود.", failed: "آپلود کامل نشد. برای تلاش دوباره پیام را ارسال کنید.",
    duration: "مدت هر پیام صوتی حداکثر پنج دقیقه است.",
    progress: "پیشرفت آپلود", cancel: "توقف آپلود", cancelled: "آپلود متوقف شد. می‌توانید دوباره تلاش کنید.",
  },
  en: {
    select: "Attach images or videos", remove: "Remove attachment", count: "You can attach up to 10 files per message.",
    size: "Each file must be larger than zero and at most 50 MB.",
    format: "This file format is unsupported.", failed: "Upload was interrupted. Send the message again to retry.",
    duration: "Voice messages can be up to five minutes long.",
    progress: "Upload progress", cancel: "Stop upload", cancelled: "Upload stopped. You can try again.",
  },
};

function selection(file: ChatDraftFile): Selection {
  return { ...file, key: crypto.randomUUID(), progress: 0 };
}

async function requestUpload(path: string, key: string, csrf: string, file: File, signal: AbortSignal) {
  return fetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": key },
    body: JSON.stringify({ filename: file.name, byte_size: file.size, mime_hint: file.type, purpose: "message" }),
    signal,
  });
}

function uploadBytes(url: string, csrf: string, file: File, signal: AbortSignal, progress: (value: number) => void) {
  return new Promise<{ status: number; code?: string }>((resolve, reject) => {
    if (signal.aborted) {
      reject(signal.reason);
      return;
    }
    const request = new XMLHttpRequest();
    const abort = () => request.abort();
    request.open("PUT", url);
    request.timeout = 4 * 60_000;
    request.setRequestHeader("X-CSRF-Token", csrf);
    request.setRequestHeader("Content-Type", "application/octet-stream");
    request.upload.onprogress = (event) => {
      if (event.lengthComputable) progress(Math.min(99, Math.round(event.loaded / event.total * 100)));
    };
    request.responseType = "json";
    request.onload = () => resolve({ status: request.status, code: request.response?.error?.code });
    request.onerror = () => reject(new Error("Upload interrupted"));
    request.ontimeout = () => reject(new Error("Upload timed out"));
    request.onabort = () => reject(new Error("Upload stopped"));
    request.onloadend = () => signal.removeEventListener("abort", abort);
    signal.addEventListener("abort", abort, { once: true });
    request.send(file);
  });
}

function failure(status: number, code?: string): UploadError {
  if (status === 413) return "size";
  if (status === 415) return "format";
  if (code === "voice_too_long") return "duration";
  return "failed";
}

export function useChatMedia({ realm, conversation, csrf, initial }: {
  realm: ChatRealm; conversation: string; csrf: string; initial: () => ChatDraftFile[];
}) {
  const [files, setFiles] = useState<Selection[]>(() => initial().map(selection));
  const [error, setError] = useState<UploadError | "cancelled">();
  const [uploading, setUploading] = useState(false);
  const keys = useRef(new Map<string, string>());
  const request = useRef<AbortController | null>(null);

  useEffect(() => () => request.current?.abort(), []);

  function add(incoming: File[], durationMs?: number) {
    setError(undefined);
    if (!incoming.length) return;
    if (files.length + incoming.length > maxFiles) {
      setError("count");
      return;
    }
    if (incoming.some((file) => file.size < 1 || file.size > maxBytes)) {
      setError("size");
      return;
    }
    if (incoming.some((file) => !mediaTypes.includes(file.type) && !(durationMs !== undefined && isVoice(file.type)))) {
      setError("format");
      return;
    }
    setFiles((existing) => [...existing, ...incoming.map((file) => selection({ file, durationMs }))]);
  }

  function remove(key: string) {
    setFiles((existing) => existing.filter((item) => item.key !== key));
    keys.current.delete(key);
    setError(undefined);
  }

  function clear() {
    setFiles([]);
    keys.current.clear();
    setError(undefined);
  }

  function setProgress(key: string, progress: number) {
    setFiles((existing) => existing.map((item) => item.key === key ? { ...item, progress } : item));
  }

  async function stage(): Promise<string[] | null> {
    if (!files.length) return [];
    if (request.current) return null;
    const controller = new AbortController();
    request.current = controller;
    setUploading(true);
    setError(undefined);
    const path = "/api/v1/" + realm + "/conversations/" + conversation + "/uploads";
    const ids: string[] = [];
    try {
      for (const item of files) {
        setProgress(item.key, 0);
        let key = keys.current.get(item.key) ?? item.key;
        let response = await requestUpload(path, key, csrf, item.file, controller.signal);
        if (response.status === 410) {
          key = crypto.randomUUID();
          keys.current.set(item.key, key);
          response = await requestUpload(path, key, csrf, item.file, controller.signal);
        }
        if (!response.ok) {
          setError(failure(response.status));
          return null;
        }
        const grant = (await response.json()) as UploadGrant;
        if (grant.state === "pending") {
          const { status, code } = await uploadBytes(grant.content_url, csrf, item.file, controller.signal,
            (percent) => setProgress(item.key, percent));
          if (status !== 202) {
            setError(failure(status, code));
            return null;
          }
        }
        setProgress(item.key, 100);
        ids.push(grant.upload_id);
      }
      return ids;
    } catch {
      setError(controller.signal.aborted ? "cancelled" : "failed");
      return null;
    } finally {
      request.current = null;
      setUploading(false);
    }
  }

  return { files, error, uploading, add, remove, clear, stage, stop: () => request.current?.abort() };
}

function MediaPreview({ src, kind }: { src: string; kind: string }) {
  if (kind.startsWith("image/")) {
    return <img src={src} alt="" loading="lazy" decoding="async" className="max-h-44 w-full object-contain" />;
  }
  if (kind.startsWith("video/")) {
    return <video src={src} controls playsInline preload="metadata" className="max-h-56 w-full" />;
  }
  return null;
}

function LocalPreview({ file, locale, durationMs }: ChatDraftFile & { locale: Locale }) {
  const [src, setSrc] = useState("");
  useEffect(() => {
    const url = URL.createObjectURL(file);
    const update = window.requestAnimationFrame(() => setSrc(url));
    return () => {
      window.cancelAnimationFrame(update);
      URL.revokeObjectURL(url);
    };
  }, [file]);
  if (!src) return null;
  if (isVoice(file.type)) return <VoicePlayer src={src} contentType={file.type} durationMs={durationMs} locale={locale} />;
  return <MediaPreview src={src} kind={file.type} />;
}

export function ChatMediaControl({ locale, upload, busy, recording, setRecording }: {
  locale: Locale; upload: ReturnType<typeof useChatMedia>; busy: boolean;
  recording: boolean; setRecording: (recording: boolean) => void;
}) {
  const text = copy[locale];
  return <div className="space-y-2">
    <label className="grid gap-1">{text.select}
      <input type="file" className="control focus-ring min-w-0 w-full" accept={mediaTypes.join(",")} multiple
        disabled={busy || recording} onChange={(event) => {
          upload.add(Array.from(event.currentTarget.files ?? []));
          event.currentTarget.value = "";
        }} />
    </label>
    <VoiceRecorder locale={locale} disabled={busy || upload.files.length === maxFiles} onBusyChange={setRecording}
      onRecorded={(file, durationMs) => upload.add([file], durationMs)} />
    {!!upload.files.length && <ul className="grid gap-2 sm:grid-cols-2">{upload.files.map(({ file, key, progress, durationMs }) => <li
      className="min-w-0 space-y-2 rounded-lg border border-border p-2" key={key}>
      <LocalPreview file={file} locale={locale} durationMs={durationMs} />
      {!isVoice(file.type) && <p className="break-all"><bdi>{file.name}</bdi></p>}
      {(upload.uploading || progress > 0) && <progress className="block w-full" max={100} value={progress}
        aria-label={text.progress} />}
      <button className="control focus-ring" type="button" disabled={busy || recording}
        onClick={() => upload.remove(key)}>{text.remove}</button>
    </li>)}</ul>}
    {upload.uploading && <button className="control focus-ring" type="button" onClick={upload.stop}>{text.cancel}</button>}
    {upload.error && <p role="alert">{text[upload.error]}</p>}
  </div>;
}

export function ChatAttachmentPreview({ realm, file, locale }: { realm: ChatRealm; file: ChatAttachment; locale: Locale }) {
  const src = "/api/v1/" + realm + "/attachments/" + file.id + "/content";
  return <div className="space-y-1">
    {isVoice(file.content_type)
      ? <VoicePlayer src={src} contentType={file.content_type} durationMs={file.duration_ms} locale={locale} />
      : <MediaPreview src={src} kind={file.content_type} />}
    <a className="focus-ring block break-all underline" href={src} download={file.filename}><bdi>{file.filename}</bdi></a>
  </div>;
}
