"use client";

import { VisitSlotPicker, type Locale } from "@bita/ui";
import { useRouter } from "next/navigation";
import { useRef, useState } from "react";

export type RefundReview = {
  id: string;
  version: number;
  status: "pending_review" | "approved_awaiting_manual_record" | "completed" | "waiting_unblock"
    | "needs_alternative" | "replacement_pending" | "rejected";
  reason?: "patient_will_attend" | "late_cancellation";
};

export function RefundReplacement({ locale, csrf, refund, mutate }: {
  locale: Locale; csrf: string; refund: RefundReview;
  mutate: (path: string, csrf: string, body: object, key: string) => Promise<Response>;
}) {
  const fa = locale === "fa";
  const router = useRouter();
  const [choosing, setChoosing] = useState(false);
  const [slot, setSlot] = useState("");
  const [working, setWorking] = useState(false);
  const [error, setError] = useState(false);
  const replay = useRef<{ slot: string; key: string } | null>(null);
  const path = `/refund-requests/${refund.id}`;
  if (!choosing) return <button className="control focus-ring justify-self-start" onClick={() => setChoosing(true)}>
    {fa ? "انتخاب زمان جایگزین" : "Choose another time"}
  </button>;

  async function submit() {
    if (!slot || working) return;
    if (replay.current?.slot !== slot) replay.current = { slot, key: crypto.randomUUID() };
    setWorking(true);
    setError(false);
    try {
      const result = await mutate(path + "/replacement", csrf, { version: refund.version, slot_id: slot }, replay.current.key);
      if (!result.ok) throw new Error("Refund replacement unavailable");
      setChoosing(false);
      router.refresh();
    } catch {
      setError(true);
    } finally {
      setWorking(false);
    }
  }

  return <form className="grid gap-2" onSubmit={(event) => { event.preventDefault(); void submit(); }}>
    <VisitSlotPicker locale={locale} endpoint={`/api/v1/patient${path}/slots`} selected={slot} onSelect={setSlot} />
    <div className="flex flex-wrap gap-2">
      <button className="control focus-ring" disabled={working || !slot}>
        {fa ? "ارسال برای تأیید کارکنان" : "Send for staff approval"}
      </button>
      <button type="button" className="control focus-ring" onClick={() => setChoosing(false)} disabled={working}>
        {fa ? "بازگشت" : "Back"}
      </button>
    </div>
    {error && <p role="alert">{fa ? "ثبت زمان ممکن نشد. وضعیت درخواست و زمان‌های آزاد را بررسی کنید."
      : "This time could not be saved. Check the request and available times."}</p>}
  </form>;
}
