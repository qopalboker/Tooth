import type { Locale } from "@bita/ui";
import { staffRoleName, type StaffRole } from "./staff-screen";

type Activity = {
  id: number;
  actor_username: string;
  actor_role: StaffRole;
  action: string;
  occurred_at: string;
};

export type PatientTimelineData = { items: Activity[]; next_before?: string };

export function PatientTimeline({ locale, data, section, canChat, href }: {
  locale: Locale; data: PatientTimelineData; section: string; canChat: boolean; href: string;
}) {
  const fa = locale === "fa";
  const actionLabels: Record<string, string> = {
    record_viewed: fa ? "مشاهده پرونده" : "Record viewed",
    attachment_downloaded: fa ? "دریافت پیوست گفتگو" : "Conversation attachment downloaded",
    conversation_closed: fa ? "بستن گفتگو" : "Conversation closed",
    visit_required_marked: fa ? "ثبت نیاز به مراجعه حضوری" : "In-person visit required",
  };
  const dateFormat = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", {
    timeZone: "Asia/Tehran", dateStyle: "medium", timeStyle: "short",
  });

  return <section className="grid gap-2" aria-labelledby="patient-timeline-heading">
    <h2 className="font-semibold" id="patient-timeline-heading">{fa ? "سابقه اقدامات" : "Activity history"}</h2>
    {canChat && <form className="flex flex-wrap items-end gap-2" action={href + "#patient-timeline-heading"}>
      <label className="grid gap-1">
        {fa ? "بخش سابقه" : "Activity section"}
        <select className="control focus-ring" name="activity_section" defaultValue={section}>
          <option value="">{fa ? "همه بخش‌های مجاز" : "All available sections"}</option>
          <option value="patient">{fa ? "پرونده" : "Patient record"}</option>
          <option value="conversation">{fa ? "گفتگو" : "Conversation"}</option>
        </select>
      </label>
      <button className="control focus-ring">{fa ? "اعمال فیلتر" : "Apply filter"}</button>
    </form>}
    {data.items.length === 0 && <p>{fa ? "هنوز اقدامی ثبت نشده است." : "No recorded activity yet."}</p>}
    <ul className="divide-y divide-border">
      {data.items.map((item) => <li className="grid gap-1 py-2 sm:grid-cols-3" key={item.id}>
        <span>{actionLabels[item.action] ?? item.action}</span>
        <span><bdi>{item.actor_username}</bdi> · {staffRoleName(locale,item.actor_role)}</span>
        <time dateTime={item.occurred_at}>{dateFormat.format(new Date(item.occurred_at))}</time>
      </li>)}
    </ul>
    {data.next_before && <a className="focus-ring justify-self-start underline" href={`${href}?${new URLSearchParams({
      activity_section: section, activity_before: data.next_before,
    })}#patient-timeline-heading`}>{fa ? "رویدادهای قدیمی‌تر" : "Older activity"}</a>}
  </section>;
}
