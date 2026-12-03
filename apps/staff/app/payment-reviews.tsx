"use client";

import type { Locale } from "@bita/ui";
import { useRef, useState, type FormEvent } from "react";

type Refund = {
  id: string;
  status: "pending_review" | "approved_awaiting_manual_record" | "completed";
  refunded_at?: string;
};

type PaymentReview = {
  payment_attempt_id: string;
  patient_name: string;
  provider: string;
  provider_id?: string;
  bank_reference?: string;
  amount_toman: number;
  refund?: Refund;
};

export type PaymentReviewPage = { items: PaymentReview[]; next_before?: string };

const labels = {
  fa: {
    heading: "بررسی پرداخت و عودت", none: "پرداختی برای بررسی وجود ندارد.", older: "موارد قدیمی‌تر",
    unknown: "پرداخت نامشخص", pending_review: "درخواست عودت در انتظار بررسی",
    approved_awaiting_manual_record: "در انتظار ثبت عودت دستی", completed: "عودت وجه انجام شد",
    track: "شناسه پیگیری", bank: "مرجع بانکی", amount: "مبلغ", currency: "تومان",
    approve: "تأیید درخواست عودت", record: "ثبت انجام عودت", note: "پس از عودت خارج از سامانه، نتیجه را ثبت کنید.",
    date: "تاریخ عودت (میلادی)", time: "ساعت عودت به وقت تهران", comment: "یادداشت اختیاری",
    error: "ثبت عودت ممکن نشد. اگر وضعیت تغییر کرده، صفحه را تازه‌سازی کنید.",
  },
  en: {
    heading: "Payment and refund review", none: "There are no payments to review.", older: "Older payments",
    unknown: "Payment unresolved", pending_review: "Refund awaiting review",
    approved_awaiting_manual_record: "Awaiting manual refund record", completed: "Refund completed",
    track: "Tracking ID", bank: "Bank reference", amount: "Amount", currency: "toman",
    approve: "Approve refund request", record: "Record completed refund", note: "Record the refund after returning the funds outside BITA.",
    date: "Refund date (Gregorian)", time: "Refund time in Tehran", comment: "Optional comment",
    error: "The refund could not be updated. Refresh the page if its status has changed.",
  },
};

function ReviewItem({ item, locale, csrf }: { item: PaymentReview; locale: Locale; csrf: string }) {
  const copy = labels[locale];
  const [refund, setRefund] = useState(item.refund);
  const [working, setWorking] = useState(false);
  const [error, setError] = useState(false);
  const retry = useRef<{ action: string; body: string; key: string } | null>(null);
  const now = new Date();
  const timeZone = "Asia/Tehran";
  const date = new Intl.DateTimeFormat("sv-SE", { timeZone }).format(now);
  const time = new Intl.DateTimeFormat("en-GB", { timeZone, hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).format(now);
  const displayDate = new Intl.DateTimeFormat(locale === "fa" ? "fa-IR" : "en-GB", {
    timeZone, dateStyle: "long", timeStyle: "short",
  });

  async function submit(action: "approve" | "manual-completion", values: object) {
    if (!refund || working) return;
    const body = JSON.stringify(values);
    if (retry.current?.action !== action || retry.current.body !== body) {
      retry.current = { body, action, key: crypto.randomUUID() };
    }
    setWorking(true);
    setError(false);
    try {
      const response = await fetch(`/api/v1/staff/refund-requests/${refund.id}/${action}`, {
        method: "POST", body,
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": retry.current.key },
      });
      if (!response.ok) throw new Error("Refund update failed");
      setRefund(await response.json() as Refund);
    } catch {
      setError(true);
    } finally {
      setWorking(false);
    }
  }

  function record(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void submit("manual-completion", Object.fromEntries(new FormData(event.currentTarget)));
  }

  return <li className="grid gap-2 rounded-lg border border-border p-3">
    <p className="font-semibold"><bdi>{item.patient_name}</bdi></p>
    <p role="status">{refund ? copy[refund.status] : copy.unknown}</p>
    <dl className="grid gap-1">
      <dt className="font-medium">{copy.amount}</dt>
      <dd>{item.amount_toman.toLocaleString(locale === "fa" ? "fa-IR" : "en-GB")} {copy.currency}</dd>
      {item.provider_id && <><dt className="font-medium">{copy.track}</dt><dd><bdi>{item.provider} {item.provider_id}</bdi></dd></>}
      {item.bank_reference && <><dt className="font-medium">{copy.bank}</dt><dd><bdi>{item.bank_reference}</bdi></dd></>}
    </dl>
    {refund?.status === "pending_review" && <button className="control focus-ring justify-self-start" disabled={working}
      onClick={() => void submit("approve", {})}>{copy.approve}</button>}
    {refund?.status === "approved_awaiting_manual_record" && <form className="grid gap-2" onSubmit={record}>
      <p>{copy.note}</p>
      <label className="grid gap-1">{copy.date}
        <input className="control focus-ring w-full max-w-xs" type="date" name="date" defaultValue={date} required />
      </label>
      <label className="grid gap-1">{copy.time}
        <input className="control focus-ring w-full max-w-xs" type="time" name="time" defaultValue={time} required />
      </label>
      <label className="grid gap-1">{copy.comment}
        <textarea className="control focus-ring w-full max-w-md" name="comment" maxLength={500} />
      </label>
      <button className="control focus-ring justify-self-start" disabled={working}>{copy.record}</button>
    </form>}
    {refund?.refunded_at && <time dateTime={refund.refunded_at}>{displayDate.format(new Date(refund.refunded_at))}</time>}
    {error && <p role="alert">{copy.error}</p>}
  </li>;
}

export function PaymentReviews({ locale, page, csrf }: { locale: Locale; page: PaymentReviewPage; csrf: string }) {
  const copy = labels[locale];
  return <section className="grid gap-3" id="payment-review">
    <h2 className="text-xl font-semibold">{copy.heading}</h2>
    {page.items.length === 0 ? <p>{copy.none}</p> : <ul className="grid gap-2">
      {page.items.map((item) => <ReviewItem key={item.payment_attempt_id} item={item} locale={locale} csrf={csrf} />)}
    </ul>}
    {page.next_before && <a className="control focus-ring justify-self-start"
      href={`/${locale}/requests?payment_before=${page.next_before}#payment-review`}>{copy.older}</a>}
  </section>;
}
