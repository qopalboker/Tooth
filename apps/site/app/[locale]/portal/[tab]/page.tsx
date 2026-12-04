import { PortalScreen } from "../portal-screen";
import { isLocale, tabs, type Tab } from "@bita/ui";
import { notFound } from "next/navigation";

const subpages = tabs.filter((tab) => tab !== "dashboard");
function isSubpage(value: string): value is Tab {
  return subpages.some((tab) => tab === value);
}

export const dynamicParams = false;
export function generateStaticParams() {
  return subpages.map((tab) => ({ tab }));
}

export default async function PanelPage({ params, searchParams }: {
  params: Promise<{ locale: string; tab: string }>;
  searchParams: Promise<{
    new?: string; request?: string; no_show_before?: string; from?: string; through?: string; status?: string;
    booking_cursor?: string; change_cursor?: string; appointment_cursor?: string;
  }>;
}) {
  const { locale, tab } = await params;
  if (!isLocale(locale) || !isSubpage(tab)) notFound();
  const query = await searchParams;
  return <PortalScreen locale={locale} tab={tab} start={tab === "chat" && query.new === "1"} historyFilters={query}
    noShowBefore={typeof query.no_show_before === "string" && /^[a-f0-9-]{36}$/.test(query.no_show_before)
      ? query.no_show_before : undefined}
    requestID={tab === "requests" && typeof query.request === "string" && /^[a-f0-9-]{36}$/.test(query.request)
      ? query.request : undefined} />;
}
