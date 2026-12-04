"use client";

import { VisitSlotPicker, useChatLive, type Locale } from "@bita/ui";
import { useRouter } from "next/navigation";
import { useRef, useState } from "react";
import { paymentMutation } from "./payment-request";

export type PatientAppointment = {
  id: string;
  starts_at: string;
  doctor?: string;
  version: number;
  status: "confirmed" | "pending_review" | "cancelled" | "no_show";
  active_change?: "pending_review" | "needs_alternative";
};

export type PatientAppointmentChange = {
  id: string;
  appointment_id: string;
  type: "reschedule" | "cancel";
  status: "pending_review" | "approved" | "rejected" | "cancelled" | "needs_alternative";
  version: number;
  requested_start?: string;
  previous_start: string;
  reason?: string;
};

function AppointmentControls({ appointment, replacement, locale, csrf }: {
  appointment: PatientAppointment; replacement?: PatientAppointmentChange; locale: Locale; csrf: string;
}) {
  const fa = locale === "fa";
  const router = useRouter();
  const [mode, setMode] = useState<"reschedule" | "cancel" | "replacement">();
  const [slot, setSlot] = useState("");
  const [working, setWorking] = useState(false);
  const [error, setError] = useState(false);
  const replay = useRef<{ fingerprint: string; key: string } | null>(null);
  const base = `/appointments/${appointment.id}`;
  async function submit() {
    if (!mode || working) return;
    const path = mode === "replacement" && replacement
      ? `/appointment-replacements/${replacement.id}/selection`
      : base + (mode === "cancel" ? "/cancellation-requests" : "/reschedule-requests");
    setWorking(true);
    setError(false);
    try {
      const payload = {
        version: mode === "replacement" ? replacement?.version : appointment.version,
        ...(mode !== "cancel" ? { slot_id: slot } : {}),
      };
      const fingerprint = path + JSON.stringify(payload);
      if (replay.current?.fingerprint !== fingerprint) replay.current = { fingerprint, key: crypto.randomUUID() };
      const result = await paymentMutation(path, csrf, payload, replay.current.key);
      if (!result.ok) {
        if (result.status === 409) router.refresh();
        throw new Error("Appointment update failed");
      }
      setMode(undefined);
      setSlot("");
      router.refresh();
    } catch {
      setError(true);
    } finally {
      setWorking(false);
    }
  }

  return <div className="grid gap-2">
    {mode ? <form className="grid gap-2" onSubmit={(event) => { event.preventDefault(); void submit(); }}>
      {mode === "cancel"
        ? <p>{fa ? "درخواست لغو برای بررسی کارکنان ثبت می‌شود. ادامه می‌دهید؟" : "Submit this cancellation request for staff review?"}</p>
        : <VisitSlotPicker locale={locale} endpoint={`/api/v1/patient${base}/slots`} selected={slot} onSelect={setSlot} />}
      <div className="flex flex-wrap gap-2">
        <button className="control focus-ring" disabled={working || mode !== "cancel" && !slot}>
          {fa ? "ثبت درخواست" : "Submit request"}
        </button>
        <button className="control focus-ring" type="button" disabled={working} onClick={() => setMode(undefined)}>
          {fa ? "بازگشت" : "Back"}
        </button>
      </div>
    </form> : <div className="flex flex-wrap gap-2">
      {replacement ? <button className="control focus-ring" onClick={() => setMode("replacement")}>
        {fa ? "انتخاب زمان جایگزین" : "Choose another time"}
      </button> : !appointment.active_change && appointment.status === "confirmed" && <>
        <button className="control focus-ring" onClick={() => setMode("reschedule")}>{fa ? "درخواست تغییر ساعت" : "Request reschedule"}</button>
        <button className="control focus-ring" onClick={() => setMode("cancel")}>{fa ? "درخواست لغو نوبت" : "Request cancellation"}</button>
      </>}
    </div>}
    {error && <p role="alert">{fa ? "ثبت ممکن نشد. وضعیت درخواست و زمان‌های آزاد را بررسی کنید." : "The request could not be saved. Check its status and available times."}</p>}
  </div>;
}

export function PatientAppointmentActions({ items, changes, blocked, locale, csrf }: {
  items: PatientAppointment[]; changes: PatientAppointmentChange[]; blocked: boolean; locale: Locale; csrf: string;
}) {
  const router = useRouter();
  useChatLive({ realm: "patient", topic: "requests", onEvent: () => router.refresh(), onReady: () => router.refresh() });
  const fa = locale === "fa";
  const visit = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    timeZone: "Asia/Tehran", dateStyle: "long", timeStyle: "short",
  });
  const statuses = fa
    ? { confirmed: "تأییدشده", pending_review: "در انتظار بررسی تغییر", cancelled: "لغوشده", no_show: "عدم مراجعه" }
    : { confirmed: "Confirmed", pending_review: "Change awaiting review", cancelled: "Cancelled", no_show: "No-show" };
  if (!items.length) return null;
  return <section className="grid gap-2">
    <h2 className="text-xl font-semibold">{fa ? "نوبت‌های ثبت‌شده" : "Your appointments"}</h2>
    <ul className="grid gap-2">{items.map((item) => <li className="grid gap-2 rounded-lg border border-border p-3" key={item.id}>
      <time dateTime={item.starts_at}>{visit.format(new Date(item.starts_at))}</time>
      <p><bdi>{item.doctor || (fa ? "پزشک انتخاب‌شده" : "Selected doctor")}</bdi></p>
      <p>{statuses[item.status]}</p>
      {!blocked && item.status !== "cancelled" && item.status !== "no_show" && <AppointmentControls key={`${item.id}:${item.version}`} appointment={item}
        replacement={changes.find((change) => change.appointment_id === item.id && change.status === "needs_alternative")}
        locale={locale} csrf={csrf} />}
    </li>)}</ul>
  </section>;
}
