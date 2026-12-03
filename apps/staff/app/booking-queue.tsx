import type { Locale } from "@bita/ui";

export type BookingReview = {
  appointment_request_id: string;
  patient_name: string;
  doctor: string;
  starts_at: string;
  deposit_toman: number;
};

export function BookingQueue({ locale, items }: { locale: Locale; items: BookingReview[] }) {
  const fa = locale === "fa";
  const visit = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    dateStyle: "long", timeStyle: "short", timeZone: "Asia/Tehran",
  });
  return <section className="grid gap-3">
    <h2 className="text-xl font-semibold">{fa ? "رزروهای در انتظار تأیید" : "Bookings awaiting approval"}</h2>
    {items.length === 0 ? <p>{fa ? "درخواست رزروی در صف نیست." : "There are no bookings in the queue."}</p>
      : <ul className="grid gap-2">{items.map((item) => <li key={item.appointment_request_id}
        className="grid gap-1 rounded-lg border border-border p-3">
        <p className="font-semibold"><bdi>{item.patient_name}</bdi></p>
        <time dateTime={item.starts_at}>{visit.format(new Date(item.starts_at))}</time>
        <p><bdi>{item.doctor}</bdi></p>
        <p>{item.deposit_toman > 0
          ? (fa ? "بیعانه تأیید شد" : "Deposit verified")
          : (fa ? "دارای دفترچه" : "Booklet")}</p>
      </li>)}</ul>}
  </section>;
}
