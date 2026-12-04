"use client";

import type { Locale } from "@bita/ui";
import Image from "next/image";
import { useCallback, useEffect, useRef, useState, type ChangeEvent } from "react";
import { ArCaptcha } from "./arcaptcha";
import { consultationIssues } from "./issues";

const formLifetime = 15 * 60 * 1000;
const maxFileSize = 50_000_000;
const maxFiles = 10;
const consentVersion = "consultation-v1";
const permanentTeeth = [1, 2, 3, 4].map((quadrant) => Array.from({ length: 8 }, (_, position) => quadrant * 10 + position + 1));

const copy = {
  fa: {
    first: "نام", last: "نام خانوادگی", mobile: "شماره موبایل", teeth: "دندان‌های دائمی", issue: "نوع مشکل",
    unknownTooth: "نمی‌دانم کدام دندان مشکل دارد",
    choose: "انتخاب نوع مشکل", description: "توضیح (اختیاری)", files: "پیوست (اختیاری)",
    fileLimit: "حداکثر ۱۰ فایل، هر فایل تا ۵۰ مگابایت.", remove: "حذف", review: "بازبینی فرم", edit: "ویرایش فرم",
    cancel: "انصراف", restart: "شروع دوباره", confirm: "تأیید و ادامه به کپچا", privacy: "حریم خصوصی",
    reviewHeading: "بازبینی اطلاعات مشاوره", captchaHeading: "چالش امنیتی",
    warning: "مشاوره آنلاین برای بررسی اولیه است و جای معاینه حضوری یا تشخیص قطعی را نمی‌گیرد. در وضعیت فوری از خدمات اورژانسی یا مراجعه حضوری کمک بگیرید. ارسال تصویر اختیاری است.",
    consent: "با پردازش اطلاعات هویتی و دندانی فرم و پیوست اختیاری برای احراز شماره و بررسی اولیه توسط تیم مجاز بیتا اندودنتیکس موافقم.",
    captcha: "برای دریافت کد، چالش امنیتی را حل کنید.", send: "ارسال کد تأیید",
    captchaUnavailable: "چالش امنیتی در حال حاضر در دسترس نیست.",
    otp: "کد تأیید پیامکی", verify: "تأیید کد", invalid: "اطلاعات و انتخاب‌ها را بررسی کنید.", failure: "مرحله ناموفق بود. دوباره تلاش کنید.",
    expired: "زمان فرم یا کد به پایان رسید. اطلاعات و پیوست‌ها پاک شدند.", cancelled: "فرم لغو شد و اطلاعات و پیوست‌ها پاک شدند.",
    submit: "ثبت مشاوره", blocked: "در حساب مسدود امکان ثبت مشاوره تازه وجود ندارد.",
    upload: "در حال انتقال پیوست‌ها", invalidFile: "نوع، محتوا یا حجم پیوست پذیرفته نشد. پیوست را حذف کنید و دوباره تلاش کنید.",
  },
  en: {
    first: "First name", last: "Last name", mobile: "Mobile number", teeth: "Permanent teeth", issue: "Concern type",
    unknownTooth: "I don't know which tooth is causing the problem",
    choose: "Select a concern", description: "Description (optional)", files: "Attachments (optional)",
    fileLimit: "Up to 10 files, 50 MB each.", remove: "Remove", review: "Review form", edit: "Edit form",
    cancel: "Cancel", restart: "Start again", confirm: "Confirm and continue to CAPTCHA", privacy: "Privacy",
    reviewHeading: "Review consultation details", captchaHeading: "Security challenge",
    warning: "Online consultation provides an initial review. It does not replace an in-person examination or a definitive diagnosis. For an urgent situation, seek emergency or in-person care. Adding an image is optional.",
    consent: "I consent to BITA Endodontics processing the identification and dental information I enter and any optional attachments to verify my number and enable the authorized team to review my concern.",
    captcha: "Complete the security challenge to receive a code.", send: "Send verification code",
    captchaUnavailable: "The security challenge is currently unavailable.",
    otp: "SMS verification code", verify: "Verify code", invalid: "Check the information and selections.", failure: "This step failed. Try again.",
    expired: "The form or code expired. Your entries and attachments were cleared.", cancelled: "The form was cancelled. Your entries and attachments were cleared.",
    submit: "Submit consultation", blocked: "A blocked account cannot start a consultation.",
    upload: "Uploading attachments", invalidFile: "The attachment type, contents or size were rejected. Remove it and try again.",
  },
};

type Stage = "edit" | "review" | "captcha" | "otp" | "ready" | "expired" | "cancelled";
type Attachment = { file: File; url: string; id: string };
type Draft = { draft_id: string; draft_credential: string; version: number };
type Challenge = { challenge_id: string; expires_at: string };
type ConsultationFields = {
  first_name: string;
  last_name: string;
  mobile: string;
  issue: string;
  description: string;
  tooth_selection: "selected" | "unknown";
  tooth_ids: number[];
};
const emptyFields: ConsultationFields = {
  first_name: "", last_name: "", mobile: "", issue: "", description: "",
  tooth_selection: "selected", tooth_ids: [],
};
const base = "/api/v1/public/consultation-drafts";
const control = "control focus-ring max-w-full text-start";

function previewable(type: string) {
  return ["image/png", "image/jpeg", "image/webp", "image/gif", "image/avif", "video/mp4", "video/webm"].includes(type);
}

class StepError extends Error {
  constructor(readonly status: number, readonly code?: string) { super("Consultation step failed"); }
}

async function stepError(response: Response) {
  const result = await response.json().catch(() => null) as { error?: { code?: string } } | null;
  return new StepError(response.status, result?.error?.code);
}

export function ConsultationForm({ locale, authenticatedCSRF, captchaSiteKey, mockCaptcha = false }: {
  locale: Locale;
  authenticatedCSRF?: string;
  captchaSiteKey?: string;
  mockCaptcha?: boolean;
}) {
  const text = copy[locale];
  const landing = !authenticatedCSRF;
  const [stage, setStage] = useState<Stage>("edit");
  const [fields, setFields] = useState(emptyFields);
  const [attachments, setAttachments] = useState<Attachment[]>([]);
  const [confirmed, setConfirmed] = useState(false);
  const [captcha, setCaptcha] = useState("");
  const [captchaAttempt, setCaptchaAttempt] = useState(0);
  const [otp, setOTP] = useState("");
  const [challenge, setChallenge] = useState("");
  const [deadline, setDeadline] = useState(0);
  const [linking, setLinking] = useState(false);
  const [uploaded, setUploaded] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const files = useRef<Attachment[]>([]);
  const formDeadline = useRef(0);
  const draft = useRef<Draft | null>(null);
  const request = useRef<AbortController | null>(null);
  const keys = useRef(new Map<string, { body: string; key: string }>());
  const form = useRef<HTMLFormElement>(null);
  const previousStage = useRef(stage);

  useEffect(() => {
    if (previousStage.current !== stage) {
      form.current?.querySelector<HTMLElement>("[data-step-focus]")?.focus();
      previousStage.current = stage;
    }
  }, [stage]);

  async function solveMockCaptcha() {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      const response = await fetch("/api/v1/public/development-captcha?challenge=1", { cache: "no-store" });
      if (!response.ok) throw new Error();
      const result = await response.json() as { status: string; challenge?: string };
      if (result.status !== "development" || !result.challenge) throw new Error();
      setCaptcha(result.challenge);
    } catch {
      setError(text.captchaUnavailable);
    } finally {
      setBusy(false);
    }
  }

  const release = useCallback(() => {
    request.current?.abort();
    request.current = null;
    for (const file of files.current) if (file.url) URL.revokeObjectURL(file.url);
    files.current = [];
    draft.current = null;
    keys.current.clear();
  }, []);

  const reset = useCallback((next: Stage) => {
    release();
    setFields(emptyFields);
    setAttachments([]);
    setConfirmed(false);
    setCaptcha("");
    setOTP("");
    setChallenge("");
    formDeadline.current = 0;
    setDeadline(0);
    setUploaded(0);
    setLinking(false);
    setBusy(false);
    setError("");
    setStage(next);
  }, [release]);

  useEffect(() => {
    const leave = () => reset("cancelled");
    window.addEventListener("pagehide", leave);
    return () => { window.removeEventListener("pagehide", leave); release(); };
  }, [release, reset]);

  useEffect(() => {
    if (!deadline) return;
    const expire = () => { if (Date.now() >= deadline) reset("expired"); };
    const timer = window.setTimeout(expire, Math.max(0, deadline - Date.now()));
    window.addEventListener("focus", expire);
    document.addEventListener("visibilitychange", expire);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener("focus", expire);
      document.removeEventListener("visibilitychange", expire);
    };
  }, [deadline, reset]);

  function selectFiles(event: ChangeEvent<HTMLInputElement>) {
    const selected = Array.from(event.currentTarget.files ?? []);
    event.currentTarget.value = "";
    if (files.current.length + selected.length > maxFiles || selected.some((file) => !file.size || file.size > maxFileSize)) {
      setError(text.fileLimit);
      return;
    }
    const next = [...files.current, ...selected.map((file) => ({
      file, id: crypto.randomUUID(), url: previewable(file.type) ? URL.createObjectURL(file) : "",
    }))];
    files.current = next;
    setAttachments(next);
    setError("");
  }

  function removeFile(id: string) {
    const preview = files.current.find((entry) => entry.id === id)?.url;
    if (preview) URL.revokeObjectURL(preview);
    files.current = files.current.filter((entry) => entry.id !== id);
    setAttachments(files.current);
  }

  async function post<T>(path: string, value: object, signal: AbortSignal, headers: Record<string, string> = {}): Promise<T> {
    const body = JSON.stringify(value);
    const prior = keys.current.get(path);
    const key = prior?.body === body ? prior.key : crypto.randomUUID();
    keys.current.set(path, { body, key });
    const response = await fetch(path, {
      method: "POST", cache: "no-store", signal,
      headers: { "Content-Type": "application/json", "Idempotency-Key": key, ...headers },
      body,
    });
    if (!response.ok) throw await stepError(response);
    return response.json() as Promise<T>;
  }

  function setField(key: "first_name" | "last_name" | "mobile" | "issue" | "description", value: string) {
    setFields((prev) => ({ ...prev, [key]: value }));
  }

  function startDeadline() {
    if (formDeadline.current) return;
    formDeadline.current = Date.now() + formLifetime;
    setDeadline(formDeadline.current);
  }

  async function submitConsultation(signal: AbortSignal) {
    let csrf = authenticatedCSRF;
    if (!csrf) {
      const session = await fetch("/api/v1/patient/me", { cache: "no-store", signal });
      if (!session.ok) throw await stepError(session);
      csrf = ((await session.json()) as { csrf_token: string }).csrf_token;
    }
    const endpoint = "/api/v1/patient/consultations";
    const auth = { "X-CSRF-Token": csrf };
    const result = await post<{ conversation_id: string; outcome: "created" | "redirected" }>(endpoint, {
      tooth_selection: fields.tooth_selection, tooth_ids: fields.tooth_ids,
      issue_type: fields.issue, description: fields.description,
      consent_version: consentVersion, consent_locale: locale, consented: confirmed,
    }, signal, auth);
    const id = encodeURIComponent(result.conversation_id);
    const submissionKey = keys.current.get(endpoint)?.key;
    if (result.outcome === "created" && files.current.length && submissionKey) {
      const scopedURL = `/api/v1/patient/conversations/${id}`;
      const ids: string[] = [];
      setStage("ready");
      setUploaded(0);
      for (const entry of files.current) {
        const grant = await post<{ upload_id: string; state: "pending" | "ready" }>(`${scopedURL}/uploads`, {
          filename: entry.file.name, byte_size: entry.file.size, mime_hint: entry.file.type || "application/octet-stream",
        }, signal, { ...auth, "Idempotency-Key": entry.id });
        if (grant.state !== "ready") {
          const content = await fetch(`/api/v1/patient/uploads/${encodeURIComponent(grant.upload_id)}/content`, {
            method: "PUT", cache: "no-store", signal, headers: auth, body: entry.file,
          });
          if (!content.ok) throw await stepError(content);
        }
        ids.push(grant.upload_id);
        setUploaded(ids.length);
      }
      setLinking(true);
      await post(`${scopedURL}/initial-attachments`, { attachment_ids: ids }, signal, {
        ...auth, "Idempotency-Key": submissionKey,
      });
    }
    if (!signal.aborted) {
      reset("edit");
      window.location.assign(`/${locale}/portal/chat/${id}`);
    }
  }

  async function authenticate() {
    if (!confirmed || request.current || (stage === "captcha" && !captcha)) return;
    if (Date.now() >= deadline) { reset("expired"); return; }
    const controller = new AbortController();
    request.current = controller;
    setBusy(true);
    setError("");
    try {
      if (stage === "captcha") {
        const flow = await post<Draft>(base, {}, controller.signal);
        if (controller.signal.aborted) return;
        draft.current = flow;
        const path = `${base}/${flow.draft_id}`;
        await post(`${path}/captcha`, { confirmed, version: flow.version, mobile: fields.mobile, captcha_token: captcha }, controller.signal, { "X-Draft-Token": flow.draft_credential });
        const issued = await post<Challenge>(`${path}/otp`, { mobile: fields.mobile }, controller.signal, { "X-Draft-Token": flow.draft_credential });
        if (controller.signal.aborted) return;
        setCaptcha("");
        setChallenge(issued.challenge_id);
        setDeadline(Math.min(deadline, Date.parse(issued.expires_at)));
        setStage("otp");
      } else if (stage === "otp" && draft.current) {
        const flow = draft.current;
        await post(`${base}/${flow.draft_id}/complete`, {
          challenge_id: challenge, otp, mobile: fields.mobile, first_name: fields.first_name, last_name: fields.last_name,
        }, controller.signal, { "X-Draft-Token": flow.draft_credential });
        if (controller.signal.aborted) return;
        setOTP("");
        setDeadline(formDeadline.current);
        setStage("ready");
        await submitConsultation(controller.signal);
      } else if (stage === "ready" || stage === "review" && !landing) {
        await submitConsultation(controller.signal);
      }
    } catch (reason) {
      if (!controller.signal.aborted) {
        if (reason instanceof StepError && reason.status === 410) reset("expired");
        else if (reason instanceof StepError && reason.code === "account_blocked") setError(text.blocked);
        else if (reason instanceof StepError && [413, 415].includes(reason.status)) setError(text.invalidFile);
        else setError(text.failure);
        if (stage === "captcha" && reason instanceof StepError && [409, 422, 503].includes(reason.status)) {
          setCaptcha("");
          setCaptchaAttempt((attempt) => attempt + 1);
          if (reason.status === 503 && draft.current) {
            keys.current.delete(`${base}/${draft.current.draft_id}/otp`);
          }
        }
      }
    } finally {
      if (request.current === controller) {
        request.current = null;
        setBusy(false);
      }
    }
  }

  if (stage === "expired" || stage === "cancelled") {
    return <><p role="status">{text[stage]}</p><button className={control} onClick={() => reset("edit")}>{text.restart}</button></>;
  }

  const issue = consultationIssues[fields.issue as keyof typeof consultationIssues];
  const unknownTooth = fields.tooth_selection === "unknown";
  return (
    <form ref={form} method="post" autoComplete="off" className="space-y-4" aria-busy={busy}
      aria-describedby={error ? "consultation-error" : undefined}
      onChangeCapture={startDeadline}
      onSubmit={(event) => {
        event.preventDefault();
        setError("");
        if (stage === "edit") {
          if ((!unknownTooth && !fields.tooth_ids.length) || !issue || (landing && (!fields.first_name.trim() || !fields.last_name.trim()))) {
            setError(text.invalid);
            return;
          }
          startDeadline();
          setStage("review");
        } else if (stage === "review" && confirmed && landing) setStage("captcha");
        else void authenticate();
      }}>
      {stage === "edit" && <>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          {landing && <>
          <label className="grid min-w-0 gap-1">{text.first}<input data-step-focus className={control} required maxLength={80} value={fields.first_name} onChange={(e) => setField("first_name", e.target.value)} /></label>
          <label className="grid min-w-0 gap-1">{text.last}<input className={control} required maxLength={80} value={fields.last_name} onChange={(e) => setField("last_name", e.target.value)} /></label>
          <label className="grid min-w-0 gap-1">{text.mobile}<input className={control} dir="ltr" type="tel" required maxLength={24} value={fields.mobile} onChange={(e) => setField("mobile", e.target.value)} /></label>
          </>}
          <div className="grid min-w-0 grid-cols-1 gap-1"><label htmlFor="consultation-issue">{text.issue}</label>
            <select id="consultation-issue" data-step-focus={!landing || undefined}
              className={`${control} w-full min-w-0`} required value={fields.issue} onChange={(e) => setField("issue", e.target.value)}>
            <option value="">{text.choose}</option>
            {Object.entries(consultationIssues).map(([code, labels]) => <option value={code} key={code}>{labels[locale === "fa" ? 0 : 1]}</option>)}
          </select></div>
        </div>
        <fieldset className="min-w-0 space-y-2">
          <legend>{text.teeth}</legend>
          <label className="control gap-2 text-start">
            <input type="checkbox" checked={unknownTooth} onChange={(event) => {
              const toothSelection = event.target.checked ? "unknown" : "selected";
              setFields((prev) => ({ ...prev, tooth_selection: toothSelection, tooth_ids: [] }));
            }} />{text.unknownTooth}
          </label>
          {permanentTeeth.map((quadrant) => <div className="flex flex-wrap gap-2" dir="ltr" key={quadrant[0]}>
            {quadrant.map((tooth) => <label className="control gap-1" key={tooth}>
              <input type="checkbox" disabled={unknownTooth} checked={fields.tooth_ids.includes(tooth)} onChange={(event) => {
                const checked = event.target.checked;
                setFields((prev) => ({
                  ...prev, tooth_ids: checked
                    ? [...prev.tooth_ids, tooth].sort((a, b) => a - b)
                    : prev.tooth_ids.filter((entry) => entry !== tooth),
                }));
              }} />{tooth}
            </label>)}
          </div>)}
        </fieldset>
        <label className="grid gap-1">{text.description}<textarea className={control} rows={3} maxLength={1000} value={fields.description} onChange={(e) => setField("description", e.target.value)} /></label>
        <label className="grid gap-1">{text.files}<input className={`${control} w-full min-w-0`} type="file" multiple accept="image/jpeg,image/png,image/webp,image/gif,image/avif,video/mp4,video/webm" aria-describedby="consultation-file-limit" onChange={selectFiles} /></label>
        <p id="consultation-file-limit">{text.fileLimit}</p>
      </>}
      {stage === "review" && <>
        <h2 className="focus-ring text-xl font-semibold" tabIndex={-1} data-step-focus>{text.reviewHeading}</h2>
        <dl className="grid gap-2 sm:grid-cols-2">
          {landing && <>
          <div><dt>{text.first}</dt><dd className="break-words">{fields.first_name} {fields.last_name}</dd></div>
          <div><dt>{text.mobile}</dt><dd><bdi>{fields.mobile}</bdi></dd></div>
          </>}
          <div><dt>{text.teeth}</dt><dd>{unknownTooth ? text.unknownTooth : <bdi>{fields.tooth_ids.join(", ")}</bdi>}</dd></div>
          <div><dt>{text.issue}</dt><dd>{issue?.[locale === "fa" ? 0 : 1]}</dd></div>
          {fields.description && <div><dt>{text.description}</dt><dd className="whitespace-pre-wrap break-words">{fields.description}</dd></div>}
        </dl>
        <p>{text.warning}</p>
        <label className="flex items-start gap-2"><input type="checkbox" checked={confirmed} required data-consent-version={consentVersion}
          onChange={(e) => setConfirmed(e.target.checked)} />{text.consent}</label>
        <a className="focus-ring underline" href={`/${locale}/privacy`}>{text.privacy}</a>
      </>}
      {(stage === "edit" || stage === "review" || stage === "ready") && attachments.length > 0 && <ul className="grid gap-3 sm:grid-cols-2">
        {attachments.map(({ id, file, url }) => <li className="surface space-y-2" key={id}>
          {url && (file.type.startsWith("video/") ? <video className="max-h-40 w-full" src={url} controls preload="metadata" /> :
            <Image className="h-28 w-full object-contain" src={url} width={176} height={112} alt="" unoptimized />)}
          <p className="break-all"><bdi>{file.name}</bdi></p>
          {(stage === "edit" || stage === "ready") && <button className={control} type="button" disabled={busy || linking} onClick={() => removeFile(id)}>{text.remove}</button>}
        </li>)}
      </ul>}
      {stage === "captcha" && <h2 className="focus-ring text-xl font-semibold" tabIndex={-1} data-step-focus>{text.captchaHeading}</h2>}
      {stage === "captcha" && (mockCaptcha ? <div className="grid gap-2 rounded-lg border border-border p-3">
        <p className="font-semibold">Development/Test CAPTCHA</p>
        <button className={control} type="button" disabled={busy || Boolean(captcha)} onClick={() => void solveMockCaptcha()}>
          {locale === "fa" ? "حل چالش آزمایشی" : "Solve mock CAPTCHA"}
        </button>
        {captcha && <p role="status">{locale === "fa" ? "چالش آزمایشی آماده تأیید است." : "Mock challenge ready for verification."}</p>}
      </div> : captchaSiteKey ? <>
        <p>{text.captcha}</p>
        <ArCaptcha key={captchaAttempt} locale={locale} siteKey={captchaSiteKey} onToken={setCaptcha} />
      </> : <p role="alert">{text.captchaUnavailable}</p>)}
      {stage === "otp" && <label className="grid gap-1">{text.otp}<input data-step-focus className={control}
        dir="ltr" autoComplete="one-time-code" inputMode="numeric" minLength={6} maxLength={6} required
        aria-describedby={error ? "consultation-error" : undefined} value={otp} onChange={(e) => setOTP(e.target.value)} /></label>}
      {stage === "ready" && busy && attachments.length > 0 && <p role="status">
        {text.upload} <bdi>{uploaded}/{attachments.length}</bdi>
      </p>}
      {error && <p id="consultation-error" role="alert">{error}</p>}
      <div className="flex flex-wrap gap-2">
        <button className={control} type="submit" disabled={busy || (stage === "captcha" && !captcha)}>
          {text[stage === "edit" ? "review" : stage === "review" && landing ? "confirm" : stage === "captcha" ? "send" : stage === "otp" ? "verify" : "submit"]}</button>
        {(stage === "review" || stage === "captcha") && <button className={control} type="button" disabled={busy} onClick={() => {
          setConfirmed(false);
          setCaptcha("");
          draft.current = null;
          keys.current.clear();
          setStage("edit");
        }}>{text.edit}</button>}
        <button className={control} type="button" onClick={() => reset("cancelled")}>{text.cancel}</button>
      </div>
    </form>
  );
}
