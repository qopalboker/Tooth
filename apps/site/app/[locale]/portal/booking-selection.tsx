"use client";

import type { Locale } from "@bita/ui";
import { useEffect, useRef, useState, type FormEvent } from "react";

import { appointmentPath, enterGateway, paymentMutation, type AppointmentRequest } from "./payment-request";

export type Eligibility = { id: string; conversation_id: string; title: string };
type Slot = { starts_at: string; ends_at: string };
type Summary = Slot & { id: string; has_booklet: boolean; deposit_toman: number };

function nextDate(date: string) {
  const civil = new Date(`${date}T00:00:00Z`);
  civil.setUTCDate(civil.getUTCDate() + 1);
  return civil.toISOString().slice(0, 10);
}

export function BookingSelection({ locale, eligibility, csrf, initialDay }: {
  locale: Locale; eligibility: Eligibility; csrf: string; initialDay: string;
}) {
  const fa = locale === "fa";
  const [day, setDay] = useState(initialDay);
  const [load, setLoad] = useState(0);
  const [slots, setSlots] = useState<Slot[]>();
  const [start, setStart] = useState("");
  const [booklet, setBooklet] = useState("");
  const [summary, setSummary] = useState<Summary>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const retry = useRef<{ body: string; key: string } | null>(null);
  const clock = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    timeZone: "Asia/Tehran", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
  });
  const dateAndTime = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    timeZone: "Asia/Tehran", dateStyle: "long", timeStyle: "short",
  });

  useEffect(() => {
    if (!day) return;
    const controller = new AbortController();
    const params = new URLSearchParams({ from: day, to: nextDate(day) });
    fetch(`/api/v1/patient/visit-eligibilities/${eligibility.id}/slots?${params}`, {
      signal: controller.signal, cache: "no-store",
    }).then(async (response) => {
      if (!response.ok) throw new Error("Availability unavailable");
      const times: Slot[] = await response.json();
      if (!controller.signal.aborted) setSlots(times);
    }).catch(() => {
      if (!controller.signal.aborted) setError(fa ? "دریافت زمان‌های آزاد ممکن نشد." : "Available times could not be loaded.");
    });
    return () => controller.abort();
  }, [eligibility.id, day, fa, load]);

  async function review(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (saving || !start || !booklet) return;
    const body = JSON.stringify({ eligibility_id: eligibility.id, slot_id: start, has_booklet: booklet === "yes" });
    if (retry.current?.body !== body) retry.current = { body, key: crypto.randomUUID() };
    setSaving(true);
    setError("");
    try {
      const response = await fetch("/api/v1/patient/booking-attempts", { method: "POST", body, headers: {
        "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": retry.current.key,
      } });
      if (response.status === 409) {
        setStart("");
        setLoad((value) => value + 1);
        setError(fa ? "این ساعت دیگر آزاد نیست. ساعت دیگری انتخاب کنید." : "This time is no longer available. Choose another.");
        return;
      }
      if (!response.ok) throw new Error("Could not save booking summary");
      setSummary(await response.json() as Summary);
    } catch {
      setError(fa ? "خلاصه ثبت نشد. دوباره تلاش کنید." : "The summary could not be saved. Try again.");
    } finally {
      setSaving(false);
    }
  }

  async function finalize() {
    if (!summary || saving) return;
    setSaving(true);
    setError("");
    let request: AppointmentRequest | undefined;
    try {
      const response = await paymentMutation(`/booking-attempts/${summary.id}/finalize`, csrf, {});
      if (response.status === 409) {
        setSummary(undefined);
        setStart("");
        setLoad((value) => value + 1);
        setError(fa ? "این انتخاب دیگر قابل ثبت نیست. درخواست‌های خود را بررسی کنید یا زمان دیگری انتخاب کنید."
          : "This selection is no longer available. Check your requests or choose another time.");
        return;
      }
      if (!response.ok) throw new Error("Could not finalize");
      request = await response.json() as AppointmentRequest;
      if (!summary.has_booklet && request.status === "payment_hold" && !request.payment) {
        const payment = await paymentMutation(`/appointment-requests/${request.appointment_request_id}/payment-attempts`, csrf, {});
        if (payment.ok) {
          const next = await payment.json() as AppointmentRequest;
          if (!next.paid && next.payment?.status === "ready") {
            enterGateway(next.payment.payment_attempt_id);
            return;
          }
        }
      }
      window.location.assign(appointmentPath(locale, request.appointment_request_id));
    } catch {
      if (request) {
        window.location.assign(appointmentPath(locale, request.appointment_request_id));
      } else {
        setError(fa ? "ثبت نهایی ممکن نشد. دوباره تلاش کنید." : "The request could not be finalized. Try again.");
      }
    } finally {
      setSaving(false);
    }
  }

  return <section className="rounded-lg border border-border p-3">
    <h3 className="font-semibold"><bdi>{eligibility.title}</bdi></h3>
    {summary ? <div className="mt-3 grid gap-2">
      <h4 className="font-semibold">{fa ? "خلاصه مراجعه" : "Visit summary"}</h4>
      <time dateTime={summary.starts_at}>{dateAndTime.format(new Date(summary.starts_at))}</time>
      <p>{summary.has_booklet
        ? (fa ? "دفترچه را هنگام مراجعه همراه داشته باشید. در صورت نداشتن دفترچه، هزینه آزاد اعمال می‌شود."
          : "Bring your booklet to the visit. Without it, the self-pay rate applies.")
        : (fa ? `بیعانه ${summary.deposit_toman.toLocaleString("fa-IR")} تومان`
          : `Deposit: ${summary.deposit_toman.toLocaleString("en-GB")} toman`)}</p>
      {summary.has_booklet && <p>{fa ? "بدون پرداخت آنلاین" : "No online payment"}</p>}
      <p>{fa ? "زمان انتخابی در خلاصه ثبت شده است و هنوز محفوظ نیست."
        : "Your selected time is saved in this summary and is still open to booking."}</p>
      <div className="flex flex-wrap gap-2">
        <button className="control focus-ring" type="button" disabled={saving} onClick={() => void finalize()}>
          {summary.has_booklet ? (fa ? "ثبت درخواست" : "Submit request") : (fa ? "تأیید و پرداخت" : "Confirm and pay")}
        </button>
        <button className="control focus-ring" type="button" disabled={saving} onClick={() => setSummary(undefined)}>
          {fa ? "ویرایش انتخاب" : "Edit selection"}
        </button>
      </div>
    </div> : <form className="mt-3 grid gap-3" onSubmit={(event) => void review(event)}>
      <label className="grid gap-1">
        {fa ? "تاریخ مراجعه (میلادی)" : "Visit date (Gregorian)"}
        <input className="control focus-ring w-full max-w-xs" type="date" value={day} min={initialDay} required
          disabled={saving} onChange={(event) => {
            setDay(event.target.value); setSlots(undefined); setStart(""); setError("");
          }} />
      </label>
      {day && !slots && !error && <p role="status">{fa ? "در حال دریافت زمان‌ها…" : "Loading times…"}</p>}
      {slots?.length === 0 && <p>{fa ? "این روز زمان آزادی ندارد." : "There are no available times on this date."}</p>}
      {!!slots?.length && <label className="grid gap-1">
        {fa ? "ساعت مراجعه به وقت تهران" : "Visit time in Tehran"}
        <select className="control focus-ring w-full max-w-xs" value={start} required disabled={saving}
          onChange={(event) => setStart(event.target.value)}>
          <option value="">{fa ? "انتخاب ساعت" : "Select a time"}</option>
          {slots.map((slot) => <option key={slot.starts_at} value={slot.starts_at}>
            {clock.format(new Date(slot.starts_at))} – {clock.format(new Date(slot.ends_at))}
          </option>)}
        </select>
      </label>}
      {!!slots?.length && <fieldset className="grid gap-2" disabled={saving}>
        <legend>{fa ? "وضعیت دفترچه" : "Booklet status"}</legend>
        <label className="flex min-h-11 items-center gap-2">
          <input type="radio" name={`booklet-${eligibility.id}`} value="yes" checked={booklet === "yes"}
            required onChange={() => setBooklet("yes")} />{fa ? "دفترچه دارم" : "I have a booklet"}
        </label>
        <label className="flex min-h-11 items-center gap-2">
          <input type="radio" name={`booklet-${eligibility.id}`} value="no" checked={booklet === "no"}
            required onChange={() => setBooklet("no")} />{fa ? "بیمار آزاد هستم" : "I am self-paying"}
        </label>
      </fieldset>}
      <button className="control focus-ring justify-self-start" type="submit" disabled={!start || !booklet || saving}>
        {fa ? "مشاهده خلاصه" : "Review summary"}
      </button>
    </form>}
    {error && <p className="mt-2" role="alert">{error}</p>}
  </section>;
}
