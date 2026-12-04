"use client";

import type { Locale } from "@bita/ui";
import { useState, type FormEvent } from "react";

export type GatewaySettings = {
  provider: string;
  version: number;
  active_environment: "sandbox" | "production";
  enabled: boolean;
  sandbox_configured: boolean;
  production_configured: boolean;
  production_allowed: boolean;
  key_available: boolean;
  sandbox_status?: "unconfigured" | "configured" | "credential_invalid" | "callback_invalid" | "environment_locked";
  production_status?: "unconfigured" | "configured" | "credential_invalid";
  last_sandbox_verified_at?: string;
};

const copy = {
  fa: {
    heading: "تنظیمات درگاه پرداخت", enabled: "فعال‌سازی درگاه", sandbox: "Sandbox",
    production: "Production", locked: "فعال‌سازی Production به تأیید جداگانه مالک نیاز دارد.",
    active: "محیط فعال", merchant: "Merchant", configured: "ثبت‌شده", missing: "ثبت‌نشده",
    clear: "پاک کردن Merchant ثبت‌شده", save: "ذخیره تنظیمات", saved: "تنظیمات درگاه ذخیره شد.",
    key: "کلید رمزنگاری تنظیمات در Backend در دسترس نیست.",
    conflict: "تنظیمات تغییر کرده است. صفحه را تازه‌سازی کنید.",
    error: "ذخیره انجام نشد. Merchant و وضعیت درگاه را بررسی کنید.",
    credential_invalid: "Merchant ثبت‌شده قابل اعتبارسنجی نیست.",
    callback_invalid: "برای فعال‌سازی، آدرس بازگشت HTTPS لازم است.",
    environment_locked: "Sandbox در محیط عملیاتی غیرفعال است.",
    lastVerified: "آخرین Verify موفق Sandbox",
    neverVerified: "هنوز Verify موفق Sandbox ثبت نشده است.",
  },
  en: {
    heading: "Payment Gateway Settings", enabled: "Enable gateway", sandbox: "Sandbox",
    production: "Production", locked: "Activating Production requires separate owner approval.",
    active: "Active environment", merchant: "Merchant", configured: "Credential saved", missing: "Credential missing",
    clear: "Remove saved Merchant", save: "Save gateway settings", saved: "Gateway settings saved.",
    key: "The settings encryption key is unavailable in the backend.",
    conflict: "The settings have changed. Refresh the page.",
    error: "Could not save. Check the Merchant and gateway status.",
    credential_invalid: "The saved Merchant could not be validated.",
    callback_invalid: "Activation requires an HTTPS callback URL.",
    environment_locked: "Sandbox is disabled in the production environment.",
    lastVerified: "Last successful Sandbox verification",
    neverVerified: "No successful Sandbox verification recorded.",
  },
};

export function PaymentGatewaySettings({ locale, csrf, initial }: { locale: Locale; csrf: string; initial: GatewaySettings }) {
  const labels = copy[locale];
  const [settings, setSettings] = useState(initial);
  const [enabled, setEnabled] = useState(initial.enabled);
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState<"saved" | "conflict" | "error">();
  const environments = [
    { id: "sandbox", label: labels.sandbox, configured: settings.sandbox_configured, status: settings.sandbox_status },
    { id: "production", label: labels.production, configured: settings.production_configured, status: settings.production_status },
  ];
  const verifiedAt = settings.last_sandbox_verified_at;
  const verificationTime = verifiedAt && new Intl.DateTimeFormat(locale === "fa" ? "fa-IR" : "en-GB", {
    dateStyle: "medium", timeStyle: "short", timeZone: "Asia/Tehran",
  }).format(new Date(verifiedAt));

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const fields = new FormData(form);
    const input: { version: number; enabled: boolean; sandbox_merchant?: string; production_merchant?: string } = {
      version: settings.version, enabled,
    };
    for (const { id } of environments) {
      const field = id === "sandbox" ? "sandbox_merchant" : "production_merchant";
      const merchant = fields.get(field);
      const clear = fields.has(`clear_${id}`);
      if (typeof merchant === "string" && merchant && clear) {
        setFeedback("error");
        return;
      }
      if (clear) input[field] = "";
      else if (typeof merchant === "string" && merchant) input[field] = merchant;
    }
    setBusy(true);
    setFeedback(undefined);
    try {
      const response = await fetch(`/api/v1/staff/settings/payment-gateways/${settings.provider}`, {
        method: "PUT",
        headers: {
          "Content-Type": "application/json", "Idempotency-Key": crypto.randomUUID(), "X-CSRF-Token": csrf,
        },
        body: JSON.stringify(input),
      });
      if (!response.ok) {
        setFeedback(response.status === 409 ? "conflict" : "error");
        return;
      }
      const updated: GatewaySettings = await response.json();
      setSettings(updated);
      setEnabled(updated.enabled);
      setFeedback("saved");
    } catch {
      setFeedback("error");
    } finally {
      form.reset();
      setBusy(false);
    }
  }

  return <section className="grid gap-3" aria-labelledby="gateway-settings-heading">
    <h2 className="text-xl font-semibold" id="gateway-settings-heading">{labels.heading}</h2>
    <p><bdi>Zibal</bdi> · {labels.active} <bdi>{labels[settings.active_environment]}</bdi></p>
    {!settings.key_available && <p role="alert">{labels.key}</p>}
    <form onSubmit={save}>
      <fieldset className="grid min-w-0 gap-4" disabled={busy || !settings.key_available}>
        <label className="flex items-center gap-2">
          <input type="checkbox" checked={enabled} disabled={settings.sandbox_status === "environment_locked" && !enabled}
            onChange={(event) => setEnabled(event.target.checked)} />
          {labels.enabled}
        </label>
        {environments.map(({ id, label, configured, status }) => <fieldset key={id} className="grid min-w-0 gap-2 rounded-lg border border-border p-3">
          <legend className="px-1 font-semibold"><bdi>{label}</bdi></legend>
          {id === "production" && !settings.production_allowed && <p>{labels.locked}</p>}
          <p>{configured ? labels.configured : labels.missing}</p>
          {(status === "credential_invalid" || status === "callback_invalid" || status === "environment_locked") &&
            <p role="status">{labels[status]}</p>}
          {id === "sandbox" && <p>{verifiedAt
            ? <>{labels.lastVerified} · <time dateTime={verifiedAt}>{verificationTime}</time></>
            : labels.neverVerified}</p>}
          <label className="grid max-w-md gap-1">
            <span><bdi>{label} {labels.merchant}</bdi></span>
            <input className="control focus-ring min-w-0" name={`${id}_merchant`} type="password"
              dir="ltr" autoComplete="new-password" maxLength={256} />
          </label>
          {configured && <label className="flex items-center gap-2">
            <input type="checkbox" name={`clear_${id}`} />{labels.clear}
          </label>}
        </fieldset>)}
        <button className="control focus-ring justify-self-start" type="submit">{labels.save}</button>
      </fieldset>
    </form>
    {feedback && <p role={feedback === "saved" ? "status" : "alert"}>{labels[feedback]}</p>}
  </section>;
}
