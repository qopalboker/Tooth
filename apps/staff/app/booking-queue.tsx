import { BookingDecisionForm } from "./appointment-workflow";
import type { Locale } from "@bita/ui";

export type BookingReview = {
  appointment_request_id: string;
  patient_name: string;
  doctor: string;
  doctor_id: string;
  version: number;
  starts_at: string;
  deposit_toman: number;
};

export function BookingQueue({ locale, items, csrf }: { locale: Locale; items: BookingReview[]; csrf?: string }) {
  const fa = locale === "fa";
  const visit = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    dateStyle: "long", timeStyle: "short", timeZone: "Asia/Tehran",
  });
  return <section className="grid gap-3">
    <h2 className="text-xl font-semibold">{fa ? "رزروهای در انتظار تأیید" : "Bookings awaiting approval"}</h2>
    {items.length === 0 ? <p>{fa ? "درخواست رزروی در صف نیست." : "There are no bookings in the queue."}</p>
      : <ul className="grid gap-2">{items.map((item) => <li id={`request-${item.appointment_request_id}`} key={item.appointment_request_id}
        className="grid gap-1 rounded-lg border border-border p-3 target:ring-2">
        <p className="font-semibold"><bdi>{item.patient_name}</bdi></p>
        <time dateTime={item.starts_at}>{visit.format(new Date(item.starts_at))}</time>
        <p><bdi>{item.doctor}</bdi></p>
        <p>{item.deposit_toman > 0
          ? (fa ? "بیعانه تأیید شد" : "Deposit verified")
          : (fa ? "دارای دفترچه" : "Booklet")}</p>
        {csrf && <BookingDecisionForm key={item.version} locale={locale} csrf={csrf} version={item.version}
          id={item.appointment_request_id} doctorID={item.doctor_id} />}
      </li>)}</ul>}
  </section>;
}
