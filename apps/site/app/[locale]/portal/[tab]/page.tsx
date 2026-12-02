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
  searchParams: Promise<{ new?: string }>;
}) {
  const { locale, tab } = await params;
  if (!isLocale(locale) || !isSubpage(tab)) notFound();
  return <PortalScreen locale={locale} tab={tab} start={tab === "chat" && (await searchParams).new === "1"} />;
}
