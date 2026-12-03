"use client";

import { useRef, useState } from "react";
import type { Locale } from "./locale";
import { VisitSlotPicker } from "./visit-slot-picker";

type FollowUp = {
  id: string;
  starts_at: string;
  status: "pending" | "reschedule_open" | "rescheduled" | "refund_requested";
  version: number;
  patient_name?: string;
  deposit_paid: boolean;
  replacement_starts_at?: string;
  refund_status?: string;
};

export type NoShowPage = { items: FollowUp[]; next_before?: string };

type Action = "reschedule" | "offer_reschedule" | "refund";

function FollowUpActions({ locale, realm, csrf, item }: {
  locale: Locale; realm: "staff" | "patient"; csrf: string; item: FollowUp;
}) {
  const fa = locale === "fa";
  const staff = realm === "staff";
  const [action, setAction] = useState<Action>();
  const [slot, setSlot] = useState("");
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const [pickerVersion, setPickerVersion] = useState(0);
  const replay = useRef<{ body: string; key: string } | null>(null);
  const base = `/api/v1/${realm}/no-show-followups/${item.id}`;
  const copy = fa ? { reschedule: "ثبت نوبت جایگزین", offer_reschedule: "باز کردن انتخاب زمان برای بیمار", refund: "ارجاع به عودت وجه" }
    : { reschedule: "Confirm replacement appointment", offer_reschedule: "Let the patient choose a time", refund: "Send for refund review" };

  async function submit() {
    if (!action || busy) return;
    const body = JSON.stringify({ version: item.version, ...(staff ? { action } : {}),
      ...(action === "reschedule" ? { slot_id: slot } : {}) });
    if (replay.current?.body !== body) replay.current = { body, key: crypto.randomUUID() };
    setBusy(true);
    setFailed(false);
    try {
      const response = await fetch(`${base}/${staff ? "decisions" : "selection"}`, {
        method: "POST", cache: "no-store", body,
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": replay.current.key },
      });
      if (!response.ok) {
        if (response.status === 409 && action === "reschedule") {
          setSlot("");
          setPickerVersion((current) => current + 1);
        }
        throw new Error("No-show update could not be confirmed");
      }
      window.location.reload();
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  }

  if (!staff && item.status !== "reschedule_open") return null;
  const choices: Action[] = item.deposit_paid ? (staff ? ["refund"] : [])
    : staff && item.status === "pending" ? ["reschedule", "offer_reschedule"] : ["reschedule"];
  return <div className="grid gap-2">
    {action ? <form className="grid gap-2" method="post" onSubmit={(event) => {
      event.preventDefault();
      void submit();
    }}>
      <p className="font-medium">{copy[action]}</p>
      {action === "reschedule" && <VisitSlotPicker key={pickerVersion} locale={locale}
        endpoint={`${base}/slots`} selected={slot} onSelect={setSlot} />}
      <div className="flex flex-wrap gap-2">
        <button className="control focus-ring" disabled={busy || action === "reschedule" && !slot}>
          {fa ? "تأیید" : "Confirm"}
        </button>
        <button className="control focus-ring" type="button" disabled={busy} onClick={() => {
          setAction(undefined);
          setSlot("");
          setFailed(false);
        }}>{fa ? "بازگشت" : "Back"}</button>
      </div>
    </form> : <div className="flex flex-wrap gap-2">
      {choices.map((choice) => <button key={choice} className="control focus-ring" onClick={() => setAction(choice)}>
        {copy[choice]}
      </button>)}
    </div>}
    {failed && <p role="alert">{fa
      ? "ثبت انجام نشد. زمان دیگری انتخاب کنید یا وضعیت پیگیری را دوباره بررسی کنید."
      : "The action failed. Choose another time or refresh to check the follow-up."}</p>}
  </div>;
}

export function NoShowFollowUps({ locale, realm, page, csrf, nextHref }: {
  locale: Locale; realm: "staff" | "patient"; page: NoShowPage; csrf?: string; nextHref?: string;
}) {
  const fa = locale === "fa";
  const date = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    dateStyle: "medium", timeStyle: "short", timeZone: "Asia/Tehran",
  });
  const labels = fa ? {
    pending: "در انتظار اقدام کارکنان", reschedule_open: "در انتظار انتخاب زمان جایگزین",
    rescheduled: "نوبت جایگزین قطعی شد", refund_requested: "ارجاع‌شده به عودت وجه",
  } : {
    pending: "Awaiting staff action", reschedule_open: "Waiting for a replacement time",
    rescheduled: "Replacement appointment confirmed", refund_requested: "Sent for refund review",
  };
  const refundLabels: Record<string, string> = fa
    ? { pending_review: "در انتظار بررسی عودت", approved_awaiting_manual_record: "در انتظار ثبت عودت",
      completed: "عودت انجام شد", rejected: "عودت رد شد" }
    : { pending_review: "Refund awaiting review", approved_awaiting_manual_record: "Awaiting manual refund record",
      completed: "Refund completed", rejected: "Refund declined" };
  return <section className="grid gap-2" id="no-show-followups">
    <h2 className="text-xl font-semibold">{fa ? "پیگیری عدم مراجعه" : "Missed appointment follow-ups"}</h2>
    {!page.items.length && <p>{fa ? "پیگیری ثبت نشده است." : "No follow-ups to display."}</p>}
    <ul className="grid gap-2">
      {page.items.map((item) => <li key={item.id} id={`request-${item.id}`} className="grid gap-2 rounded-lg border border-border p-3 target:ring-2">
        {item.patient_name && <p className="break-words font-semibold"><bdi>{item.patient_name}</bdi></p>}
        <p>{fa ? "نوبت عدم مراجعه" : "Missed appointment"}{" "}
          <time dateTime={item.starts_at}>{date.format(new Date(item.starts_at))}</time>
        </p>
        <p>{labels[item.status]}</p>
        {item.replacement_starts_at && <time dateTime={item.replacement_starts_at}>{date.format(new Date(item.replacement_starts_at))}</time>}
        {item.refund_status && <p>{refundLabels[item.refund_status] ?? item.refund_status}</p>}
        {item.deposit_paid && item.status === "pending" && <p>{fa
          ? "تغییر زمان نوبت دارای بیعانه در انتظار تعیین تکلیف مالی است."
          : "Rescheduling an appointment with a deposit is awaiting a payment policy decision."}</p>}
        {csrf && (item.status === "pending" || item.status === "reschedule_open") &&
          <FollowUpActions key={item.version} locale={locale} realm={realm} csrf={csrf} item={item} />}
      </li>)}
    </ul>
    {nextHref && <a className="focus-ring justify-self-start underline" href={nextHref}>{fa ? "پیگیری‌های قدیمی‌تر" : "Older follow-ups"}</a>}
  </section>;
}
