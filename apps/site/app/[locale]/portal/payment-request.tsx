"use client";

import { useChatLive, type Locale } from "@bita/ui";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { RefundReplacement, type RefundReview } from "./refund-replacement";
import { requestStatus } from "./request-history";

export type AppointmentRequest = {
  appointment_request_id: string;
  starts_at: string;
  doctor?: string;
  deposit_toman: number;
  status: "payment_hold" | "pending_review" | "confirmed" | "rejected" | "cancelled" | "expired" | "no_show";
  payment?: { payment_attempt_id: string; status: string };
  can_retry: boolean;
  paid: boolean;
  unresolved: boolean;
  decision_reason?: string;
  refund_status?: RefundReview["status"];
  refund?: RefundReview;
};

export function appointmentPath(locale: Locale, id: string) {
  return `/${locale}/portal/requests?request=${id}`;
}

export async function paymentMutation(path: string, csrf: string, payload: object, key = crypto.randomUUID()) {
  return fetch(`/api/v1/patient${path}`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": key },
    body: JSON.stringify(payload),
  });
}

export function enterGateway(id: string) {
  window.location.assign(`/api/v1/patient/payment-attempts/${id}/redirect`);
}

export function PaymentRequest({ initial, locale, csrf, blocked }: {
  initial: AppointmentRequest; locale: Locale; csrf: string; blocked: boolean;
}) {
  const fa = locale === "fa";
  const router = useRouter();
  const [local, setLocal] = useState<{ source: AppointmentRequest; value: AppointmentRequest }>();
  const item = local?.source === initial ? local.value : initial;
  const setItem = (value: AppointmentRequest) => setLocal({ source: initial, value });
  useChatLive({ realm: "patient", topic: "requests",
    onEvent: (event) => { if (event.data.request_id === initial.appointment_request_id) router.refresh(); },
    onReady: () => router.refresh(),
  });
  const [stage, setStage] = useState<"status" | "review" | "cancel">("status");
  const [working, setWorking] = useState(false);
  const [error, setError] = useState("");
  const refundStatus = fa
    ? { pending_review: "عودت در انتظار بررسی است.", approved_awaiting_manual_record: "درخواست عودت تأیید شد.",
      completed: "عودت وجه انجام شد.", waiting_unblock: "بررسی عودت در انتظار رفع مسدودی است.",
      needs_alternative: "برای ادامهٔ بررسی، زمان جایگزین انتخاب کنید.",
      replacement_pending: "زمان جایگزین در انتظار تأیید کارکنان است.", rejected: "درخواست عودت رد شد." }
    : { pending_review: "The refund is awaiting review.", approved_awaiting_manual_record: "The refund request was approved.",
      completed: "The refund is complete.", waiting_unblock: "Refund review is waiting for the account to be unblocked.",
      needs_alternative: "Choose another time to continue the review.",
      replacement_pending: "The replacement time is awaiting staff approval.", rejected: "The refund request was declined." };
  const path = `/appointment-requests/${item.appointment_request_id}`;
  const selecting = item.status === "expired";
  const awaiting = item.status === "payment_hold" && !item.paid && !blocked;
  const payment = item.payment;
  const date = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    dateStyle: "long", timeStyle: "short", timeZone: "Asia/Tehran",
  }).format(new Date(item.starts_at));

  async function submit(action: "payment-attempts" | "cancel-payment") {
    setWorking(true);
    setError("");
    try {
      const response = await paymentMutation(path + "/" + action, csrf, action === "cancel-payment"
        ? { confirmed: true }
        : { previous_payment_attempt_id: payment?.payment_attempt_id ?? null });
      if (response.status === 409 || response.status === 410) {
        const updated = await fetch(`/api/v1/patient${path}`, { cache: "no-store" });
        if (updated.ok) {
          setItem(await updated.json() as AppointmentRequest);
          setStage("status");
          return;
        }
      }
      if (!response.ok) throw new Error("Request update failed");
      const next = await response.json() as AppointmentRequest;
      setItem(next);
      setStage("status");
      if (action === "payment-attempts" && !next.paid && next.payment?.status === "ready") {
        enterGateway(next.payment.payment_attempt_id);
      }
    } catch {
      setError(fa ? "به‌روزرسانی درخواست ممکن نشد. دوباره تلاش کنید." : "The request could not be updated. Try again.");
    } finally {
      setWorking(false);
    }
  }

  return <section className="grid gap-3 rounded-lg border border-border p-3">
    <h2 className="text-xl font-semibold">{stage === "review"
      ? (fa ? "تأیید اطلاعات نوبت" : "Confirm appointment details")
      : (fa ? "وضعیت درخواست رزرو" : "Booking request status")}</h2>
    <dl className="grid gap-1">
      <dt className="font-medium">{fa ? "تاریخ و ساعت مراجعه به وقت تهران" : "Appointment date and time in Tehran"}</dt>
      <dd><time dateTime={item.starts_at}>{date}</time></dd>
      <dt className="font-medium">{fa ? "پزشک" : "Doctor"}</dt>
      <dd><bdi>{item.doctor || (fa ? "پزشک انتخاب‌شده" : "Selected doctor")}</bdi></dd>
      <dt className="font-medium">{fa ? "مبلغ بیعانه" : "Deposit amount"}</dt>
      <dd>{item.deposit_toman.toLocaleString(fa ? "fa-IR" : "en-GB")} {fa ? "تومان" : "toman"}</dd>
    </dl>
    <p role="status">{requestStatus[locale][item.status]}</p>
    {item.paid && <p>{item.status === "expired" || item.status === "cancelled"
      ? (fa ? "پرداخت تأیید شد و مطب آن را برای تعیین تکلیف بررسی می‌کند."
        : "Payment was verified and is with the clinic for review.")
      : (fa ? "پرداخت با موفقیت تأیید شد." : "Payment was verified successfully.")}</p>}
    {item.refund_status && <p role="status">{refundStatus[item.refund_status]}</p>}
    {item.status !== "no_show" && item.refund?.status === "rejected" && <p>{item.refund.reason === "late_cancellation"
      ? (fa ? "لغو نوبت دیرتر از مهلت مجاز انجام شده است." : "The appointment was cancelled after the allowed deadline.")
      : (fa ? "بیمار حضور پیدا می‌کند." : "The patient will attend.")}</p>}
    {!blocked && item.refund?.status === "needs_alternative" && <RefundReplacement key={item.refund.version}
      refund={item.refund} locale={locale} csrf={csrf} mutate={paymentMutation} />}
    {selecting && !item.paid && <p>{fa ? "مهلت این درخواست تمام شده است. زمان آزاد دیگری انتخاب کنید."
      : "This request has expired. Choose another available time."}</p>}
    {!item.paid && item.unresolved && <p role="status">{fa
      ? "وضعیت پرداخت قبلی نامشخص است. اگر وجه از حساب شما کسر شده، پیش از پرداخت مجدد با مطب تماس بگیرید."
      : "Your previous payment is unresolved. If you were charged, contact the clinic before paying again."}</p>}
    {awaiting && stage === "status" && <div className="flex flex-wrap gap-2">
      {item.can_retry && <button className="control focus-ring" onClick={() => setStage("review")}>
        {fa ? "تلاش مجدد" : "Try again"}
      </button>}
      {!payment && <button className="control focus-ring" onClick={() => setStage("review")}>
        {fa ? "ادامه پرداخت" : "Continue to payment"}
      </button>}
      {payment?.status === "ready" && <button className="control focus-ring"
        onClick={() => enterGateway(payment.payment_attempt_id)}>{fa ? "ادامه به درگاه" : "Continue to gateway"}</button>}
      <button className="control focus-ring" onClick={() => setStage("cancel")}>{fa ? "لغو نوبت" : "Cancel booking"}</button>
    </div>}
    {awaiting && stage !== "status" && <div className="grid gap-2">
      {stage === "cancel" && <p>{fa ? "آیا از لغو این درخواست مطمئن هستید؟" : "Do you want to cancel this request?"}</p>}
      <div className="flex flex-wrap gap-2">
        <button className="control focus-ring" disabled={working}
          onClick={() => void submit(stage === "cancel" ? "cancel-payment" : "payment-attempts")}>
          {stage === "cancel" ? (fa ? "تأیید لغو" : "Confirm cancellation") : (fa ? "تأیید و پرداخت" : "Confirm and pay")}
        </button>
        <button className="control focus-ring" disabled={working} onClick={() => setStage("status")}>
          {fa ? "بازگشت" : "Back"}
        </button>
      </div>
    </div>}
    {!item.paid && (item.unresolved || payment?.status === "creating") && stage === "status" && <a className="control focus-ring justify-self-start"
      href={appointmentPath(locale, item.appointment_request_id)}>{fa ? "بررسی دوباره وضعیت" : "Check status again"}</a>}
    {error && <p role="alert">{error}</p>}
    <a className="control focus-ring justify-self-start" href={`/${locale}/portal/requests`}>
      {selecting && !blocked ? (fa ? "انتخاب زمان دیگر" : "Choose another time") : (fa ? "درخواست‌ها" : "Requests")}
    </a>
  </section>;
}
