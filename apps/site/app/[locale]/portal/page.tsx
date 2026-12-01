import { PortalScreen } from "./portal-screen";
import { isLocale } from "@bita/ui";
import { notFound } from "next/navigation";

export default async function Dashboard({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  return <PortalScreen locale={locale} tab="dashboard" />;
}
