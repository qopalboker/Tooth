import type { Locale } from "./locale";

export type RequestPage<T> = { items: T[]; next_cursor?: string };
export type RequestDates = { from?: string; through?: string };

export function requestDateFilters(input: { from?: unknown; through?: unknown }): { from: string; through: string } {
  const date = (value: unknown) => typeof value === "string" && /^\d{4}-\d{2}-\d{2}$/.test(value) ? value : "";
  return { from: date(input.from), through: date(input.through) };
}

export function RequestHistoryFilters({ locale, href, dates, status, search }: {
  locale: Locale;
  href: string;
  dates: RequestDates;
  status?: { name: string; value: string; options: Record<string, string>; label: string };
  search?: { value: string; label: string };
}) {
  const fa = locale === "fa";
  return <form className="grid gap-3 sm:flex sm:flex-wrap sm:items-end" action={href} role="search">
    {search && <label className="grid min-w-0 gap-1">
      {search.label}
      <input className="control focus-ring min-w-0 text-start" name="q" type="search" defaultValue={search.value} maxLength={120} />
    </label>}
    <label className="grid gap-1">
      {fa ? "از تاریخ میلادی" : "From date"}
      <input className="control focus-ring" name="from" type="date" defaultValue={dates.from} />
    </label>
    <label className="grid gap-1">
      {fa ? "تا تاریخ میلادی" : "Through date"}
      <input className="control focus-ring" name="through" type="date" defaultValue={dates.through} />
    </label>
    {status && <label className="grid min-w-0 gap-1">
      {status.label}
      <select className="control focus-ring w-full min-w-0" name={status.name} defaultValue={status.value}>
        <option value="">{fa ? "همه وضعیت‌ها" : "All statuses"}</option>
        {Object.entries(status.options).map(([value, name]) => <option value={value} key={value}>{name}</option>)}
      </select>
    </label>}
    <button className="control focus-ring justify-self-start">{fa ? "اعمال فیلتر" : "Apply filters"}</button>
  </form>;
}
