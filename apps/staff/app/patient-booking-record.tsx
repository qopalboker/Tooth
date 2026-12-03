import type { Locale } from "@bita/ui";

export const bookingRecordStatuses = {
  fa: { pending_review: "در انتظار تأیید", confirmed: "تأییدشده", expired: "منقضی‌شده - بدون پیگیری",
    cancelled: "لغوشده", rejected: "ردشده", no_show: "عدم مراجعه" },
  en: { pending_review: "Awaiting approval", confirmed: "Confirmed", expired: "Expired without review",
    cancelled: "Cancelled", rejected: "Declined", no_show: "No-show" },
};

export type BookingRecord = {
  appointment_request_id: string;
  starts_at: string;
  status: keyof typeof bookingRecordStatuses.fa;
  doctor?: string;
  conversation_id?: string;
};

export function PatientBookingRecord({ items, locale }: { items: BookingRecord[]; locale: Locale }) {
  const fa = locale === "fa";
  const visit = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    timeZone: "Asia/Tehran", dateStyle: "long", timeStyle: "short",
  });
  return <section className="grid gap-2">
    <h2 className="font-semibold">{fa ? "سوابق درخواست رزرو" : "Booking request history"}</h2>
    {!items.length ? <p>{fa ? "درخواست رزروی ثبت نشده است." : "No bookings have been submitted."}</p>
      : <ul className="grid gap-2">
        {items.map((item) => <li className="grid gap-1 rounded-lg border border-border p-3" key={item.appointment_request_id}>
          <time dateTime={item.starts_at}>{visit.format(new Date(item.starts_at))}</time>
          <p>{bookingRecordStatuses[locale][item.status]}</p>
          {item.doctor && <p><bdi>{item.doctor}</bdi></p>}
          {item.conversation_id && <a className="focus-ring justify-self-start underline" href={`/${locale}/chat/${item.conversation_id}`}>
            {fa ? "گفتگوی مرتبط" : "Related conversation"}
          </a>}
        </li>)}
      </ul>}
  </section>;
}
