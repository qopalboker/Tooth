"use client";

import type { Locale } from "@bita/ui";
import { useEffect, useRef, useState, type FormEvent } from "react";

type Stage = "mobile" | "otp" | "profile";

export function PatientLogin({ locale }: { locale: Locale }) {
  const [stage, setStage] = useState<Stage>("mobile");
  const [mobile, setMobile] = useState("");
  const [challenge, setChallenge] = useState("");
  const [proof, setProof] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const intent = useRef<{ attempt: string; key: string } | null>(null);
  const firstField = useRef<HTMLInputElement>(null);
  const previousStep = useRef("");
  const fa = locale === "fa";
  const step = stage + challenge;

  useEffect(() => {
    if (previousStep.current && previousStep.current !== step) firstField.current?.focus();
    previousStep.current = step;
  }, [step]);

  async function sendStep(path: string, payload: Record<string, string>) {
    if (busy) return;
    const body = JSON.stringify(payload);
    const attempt = path + body;
    if (intent.current?.attempt !== attempt) {
      intent.current = { attempt, key: crypto.randomUUID() };
    }
    setBusy(true);
    setError("");
    try {
      const response = await fetch(`/api/v1/public/login/${path}`, {
        method: "POST",
        headers: { "Content-Type": "application/json", "Idempotency-Key": intent.current.key },
        body,
      });
      const result = await response.json() as { challenge_id?: string; profile_proof?: string };
      if (!response.ok) {
        const messages: Record<number, [string, string]> = {
          410: ["کد منقضی شده است. کد تازه بگیرید.", "This code has expired. Request a new one."],
          422: ["اطلاعات واردشده را بررسی کنید.", "Check what you entered and try again."],
          429: ["کمی بعد دوباره امتحان کنید.", "Wait a moment and try again."],
        };
        setError((messages[response.status] ?? ["ورود در دسترس نیست.", "Sign-in is unavailable."])[fa ? 0 : 1]);
        return;
      }
      intent.current = null;
      if (result.challenge_id) {
        setChallenge(result.challenge_id);
        setStage("otp");
      } else if (result.profile_proof) {
        setProof(result.profile_proof);
        setStage("profile");
      } else {
        window.location.assign(`/${locale}/portal`);
      }
    } catch {
      setError(fa ? "ارتباط برقرار نشد. دوباره تلاش کنید." : "Connection failed. Try again.");
    } finally {
      setBusy(false);
    }
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const values = new FormData(event.currentTarget);
    if (stage === "mobile") {
      const number = String(values.get("mobile"));
      setMobile(number);
      void sendStep("otp", { mobile: number });
    } else if (stage === "otp") {
      void sendStep("verify", { challenge_id: challenge, otp: String(values.get("otp")) });
    } else {
      void sendStep("profile", {
        proof, first_name: String(values.get("first_name")), last_name: String(values.get("last_name")),
      });
    }
  }

  return (
    <form method="post" className="grid gap-4" onSubmit={submit} aria-busy={busy}
      aria-describedby={error ? "patient-login-error" : undefined} key={step}>
      {stage === "mobile" && <label className="grid gap-1">
        <span>{fa ? "شماره موبایل" : "Mobile number"}</span>
        <input ref={firstField} className="control focus-ring text-start" name="mobile" type="tel" dir="ltr" autoComplete="tel"
          defaultValue={mobile} maxLength={24} required />
      </label>}
      {stage === "otp" && <label className="grid gap-1">
        <span>{fa ? "کد تأیید" : "Verification code"}</span>
        <input ref={firstField} className="control focus-ring text-start" name="otp" inputMode="numeric" dir="ltr"
          aria-describedby={error ? "patient-login-error" : undefined}
          autoComplete="one-time-code" minLength={6} maxLength={6} required />
      </label>}
      {stage === "profile" && <>
        <label className="grid gap-1">
          <span>{fa ? "نام" : "First name"}</span>
          <input ref={firstField} className="control focus-ring text-start" name="first_name" autoComplete="given-name" maxLength={80} required />
        </label>
        <label className="grid gap-1">
          <span>{fa ? "نام خانوادگی" : "Last name"}</span>
          <input className="control focus-ring text-start" name="last_name" autoComplete="family-name" maxLength={80} required />
        </label>
      </>}
      {error && <p id="patient-login-error" role="alert">{error}</p>}
      <button className="control focus-ring font-semibold" type="submit" disabled={busy}>
        {busy ? (fa ? "در حال انجام…" : "Please wait…") : stage === "mobile" ? (fa ? "ارسال کد" : "Send code") : (fa ? "ادامه" : "Continue")}
      </button>
      {stage === "otp" && <div className="flex flex-wrap gap-2">
        <button className="control focus-ring" type="button" disabled={busy} onClick={() => void sendStep("otp", { mobile })}>
          {fa ? "ارسال دوباره" : "Resend code"}
        </button>
        <button className="control focus-ring" type="button" disabled={busy} onClick={() => { setError(""); setStage("mobile"); }}>
          {fa ? "ویرایش شماره" : "Edit number"}
        </button>
      </div>}
    </form>
  );
}
