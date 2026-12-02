"use client";

import { useEffect, useRef, useState } from "react";
import type { Locale } from "./locale";

const maxDurationMs = 5 * 60_000;
const webm = "audio/webm";
const mp4 = "audio/mp4";
const opus = `${webm};codecs=opus`;
const aac = `${mp4};codecs=mp4a.40.2`;

const copy = {
  fa: {
    start: "ضبط پیام صوتی", stop: "پایان ضبط", cancel: "لغو ضبط", waiting: "در انتظار دسترسی به میکروفون…",
    forbidden: "دسترسی به میکروفون داده نشد.", unsupported: "این مرورگر از ضبط پیام صوتی پشتیبانی نمی‌کند.",
    failed: "ضبط پیام صوتی کامل نشد.", voice: "پیام صوتی", retry: "تلاش دوباره برای پخش پیام صوتی",
  },
  en: {
    start: "Record voice message", stop: "Stop recording", cancel: "Cancel recording", waiting: "Waiting for microphone access…",
    forbidden: "Microphone access was denied.", unsupported: "This browser does not support voice recording.",
    failed: "Could not record a voice message.", voice: "Voice message", retry: "Retry voice playback",
  },
};

export function isVoice(contentType: string) {
  return contentType === webm || contentType === mp4;
}

export function VoiceDuration({ locale, milliseconds }: { locale: Locale; milliseconds: number }) {
  const seconds = Math.floor(milliseconds / 1000);
  const digits = new Intl.NumberFormat(locale, { minimumIntegerDigits: 2, useGrouping: false });
  return <bdi dir="ltr">{digits.format(Math.floor(seconds / 60))}:{digits.format(seconds % 60)}</bdi>;
}

type Capture = {
  recorder?: MediaRecorder;
  stream?: MediaStream;
  startedAt?: number;
  endedAt?: number;
  timer?: number;
  interval?: number;
  removeListeners?: () => void;
};

function release(capture: Capture) {
  window.clearTimeout(capture.timer);
  window.clearInterval(capture.interval);
  capture.removeListeners?.();
  if (capture.recorder && capture.recorder.state !== "inactive") capture.recorder.stop();
  capture.stream?.getTracks().forEach((track) => track.stop());
}

export function VoiceRecorder({ locale, disabled, onBusyChange, onRecorded }: {
  locale: Locale; disabled: boolean; onBusyChange: (busy: boolean) => void; onRecorded: (file: File, durationMs: number) => void;
}) {
  const text = copy[locale];
  const active = useRef<Capture | null>(null);
  const [status, setStatus] = useState<"requesting" | "recording" | "finishing">();
  const [elapsed, setElapsed] = useState(0);
  const [error, setError] = useState<"unsupported" | "forbidden" | "failed">();

  useEffect(() => () => {
    const capture = active.current;
    active.current = null;
    if (capture) release(capture);
    onBusyChange(false);
  }, [onBusyChange]);

  function finish(capture: Capture) {
    if (active.current !== capture) return;
    active.current = null;
    release(capture);
    setStatus(undefined);
    onBusyChange(false);
  }

  function stop(capture: Capture) {
    if (active.current !== capture || capture.recorder?.state !== "recording") return;
    capture.endedAt = performance.now();
    setStatus("finishing");
    release(capture);
  }

  async function start() {
    if (active.current) return;
    setError(undefined);
    const mimeType = typeof MediaRecorder !== "undefined" && typeof MediaRecorder.isTypeSupported === "function" &&
      [opus, aac, mp4].find((type) => MediaRecorder.isTypeSupported(type));
    if (!mimeType || !navigator.mediaDevices?.getUserMedia) {
      setError("unsupported");
      return;
    }

    const capture: Capture = {};
    active.current = capture;
    onBusyChange(true);
    setStatus("requesting");
    setElapsed(0);
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: { channelCount: { ideal: 1 } }, video: false });
      if (active.current !== capture) {
        stream.getTracks().forEach((track) => track.stop());
        return;
      }
      capture.stream = stream;
      const recorder = new MediaRecorder(stream, { mimeType, audioBitsPerSecond: 32_000 });
      capture.recorder = recorder;
      const chunks: Blob[] = [];
      const elapsedMs = () => Math.min(maxDurationMs, (capture.endedAt ?? performance.now()) - (capture.startedAt ?? performance.now()));
      const end = () => stop(capture);
      const update = () => {
        const now = elapsedMs();
        setElapsed(now);
        if (now >= maxDurationMs) end();
      };
      const track = stream.getAudioTracks()[0];
      track?.addEventListener("ended", end);
      document.addEventListener("visibilitychange", update);
      capture.removeListeners = () => {
        track?.removeEventListener("ended", end);
        document.removeEventListener("visibilitychange", update);
      };
      recorder.ondataavailable = ({ data }) => { if (data.size) chunks.push(data); };
      recorder.onerror = () => {
        if (active.current !== capture) return;
        finish(capture);
        setError("failed");
      };
      recorder.onstop = () => {
        if (active.current !== capture) return;
        const type = mimeType.startsWith(webm) ? webm : mp4;
        const duration = elapsedMs();
        const actualType = chunks[0]?.type || recorder.mimeType;
        const codec = /;\s*codecs\s*=\s*"?([^";]+)"?/i.exec(actualType)?.[1]?.trim().toLowerCase();
        finish(capture);
        if (codec && !(type === webm ? codec === "opus" : codec === "aac" || /^mp4a(?:\.[0-9a-f]+)*$/.test(codec))) {
          setError("unsupported");
          return;
        }
        const file = new File(chunks, type === webm ? "voice-message.webm" : "voice-message.m4a", { type });
        if (file.size && duration > 0) onRecorded(file, duration);
        else setError("failed");
      };
      recorder.start();
      capture.startedAt = performance.now();
      capture.timer = window.setTimeout(end, maxDurationMs);
      capture.interval = window.setInterval(update, 100);
      setStatus("recording");
    } catch (reason) {
      if (active.current !== capture) return;
      finish(capture);
      setError(reason instanceof DOMException && reason.name === "NotAllowedError" ? "forbidden" : "failed");
    }
  }

  return <div className="space-y-2">
    {!status && <button className="control focus-ring" type="button" disabled={disabled}
      onClick={() => void start()}>{text.start}</button>}
    {status === "requesting" && <p role="status">{text.waiting}</p>}
    {(status === "recording" || status === "finishing") && <div className="flex flex-wrap items-center gap-2">
      <VoiceDuration locale={locale} milliseconds={elapsed} />
      <button className="control focus-ring" type="button" disabled={status === "finishing"}
        onClick={() => { if (active.current) stop(active.current); }}>{text.stop}</button>
    </div>}
    {status && <button className="control focus-ring" type="button"
      onClick={() => { if (active.current) finish(active.current); }}>{text.cancel}</button>}
    {error && <p role="alert">{text[error]}</p>}
  </div>;
}

export function VoicePlayer({ locale, src, contentType, durationMs }: {
  locale: Locale; src: string; contentType: string; durationMs?: number;
}) {
  const audio = useRef<HTMLAudioElement>(null);
  const [fallback, setFallback] = useState(false);
  const [failed, setFailed] = useState(false);
  const text = copy[locale];
  const originalType = contentType === webm ? opus : aac;
  const alternateType = contentType === webm ? aac : opus;
  const hasAlternate = !src.startsWith("blob:");
  const [preferAlternate] = useState(() => {
    if (!hasAlternate || typeof Audio === "undefined") return false;
    const element = new Audio();
    return !!element.canPlayType(alternateType) && !element.canPlayType(originalType);
  });

  return <div className="space-y-1">
    {durationMs !== undefined && <p>{text.voice} · <VoiceDuration locale={locale} milliseconds={durationMs} /></p>}
    <audio ref={audio} className="w-full max-w-full" controls preload="metadata" aria-label={text.voice}
      src={preferAlternate !== fallback ? src + "?variant=playback" : src}
      onError={() => {
        const otherType = preferAlternate ? originalType : alternateType;
        if (hasAlternate && !fallback && audio.current?.canPlayType(otherType)) setFallback(true);
        else setFailed(true);
      }} />
    {failed && <button className="control focus-ring" type="button" onClick={() => {
      setFailed(false);
      audio.current?.load();
    }}>{text.retry}</button>}
  </div>;
}
