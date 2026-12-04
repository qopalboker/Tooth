import type { Locale } from "@bita/ui";

export const requestStatus = {
  fa: {
    payment_hold: "در انتظار پرداخت", pending_review: "در انتظار تأیید کارکنان",
    confirmed: "تأییدشده", rejected: "ردشده", cancelled: "لغوشده", expired: "منقضی‌شده", no_show: "عدم مراجعه",
  },
  en: {
    payment_hold: "Awaiting payment", pending_review: "Awaiting staff approval",
    confirmed: "Confirmed", rejected: "Declined", cancelled: "Cancelled", expired: "Expired", no_show: "No-show",
  },
};

const requestTypes = ["booking", "reschedule", "cancel"] as const;

export type RequestHistoryItem = {
  id: string;
  type: typeof requestTypes[number];
  status: string;
  href?: string;
  time?: string;
  cancel_reason?: string;
  refund_status?: "pending_review" | "approved_awaiting_manual_record" | "completed" | "rejected";
};

const copies = {
  fa: {
    booking: "درخواست رزرو", reschedule: "درخواست تغییر زمان", cancel: "درخواست لغو",
    empty: "درخواستی ثبت نشده است.", reason: "علت لغو", refund: "وضعیت عودت",
    pending_review: "در انتظار بررسی", approved_awaiting_manual_record: "در انتظار ثبت عودت",
    completed: "عودت انجام شد", rejected: "رد شد",
  },
  en: {
    booking: "Booking requests", reschedule: "Reschedule requests", cancel: "Cancellation requests",
    empty: "No requests yet.", reason: "Cancellation reason", refund: "Refund status",
    pending_review: "Pending review", approved_awaiting_manual_record: "Awaiting refund record",
    completed: "Refund completed", rejected: "Rejected",
  },
};

export function RequestHistory({ locale, items }: { locale: Locale; items: readonly RequestHistoryItem[] }) {
  const copy = copies[locale];
  return <div className="grid gap-3 lg:grid-cols-3">
    {requestTypes.map((type) => {
      const group = items.filter((item) => item.type === type);
      return <section className="rounded-lg border border-border p-3" key={type}>
        <h2 className="font-semibold">{copy[type]}</h2>
        {group.length === 0 ? <p>{copy.empty}</p> : <ul className="mt-2 grid gap-2">
          {group.map((item) => <li className="rounded-lg bg-sage p-3" key={item.id}>
            <p>{item.href ? <a className="focus-ring underline" href={item.href}>{item.status}</a> : item.status}</p>
            {item.time && <p>{item.time}</p>}
            {(item.cancel_reason || item.refund_status) && <dl className="grid gap-1">
              {item.cancel_reason && <><dt className="font-medium">{copy.reason}</dt><dd>{item.cancel_reason}</dd></>}
              {item.refund_status && <><dt className="font-medium">{copy.refund}</dt><dd>{copy[item.refund_status]}</dd></>}
            </dl>}
          </li>)}
        </ul>}
      </section>;
    })}
  </div>;
}
