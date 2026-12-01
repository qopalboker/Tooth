import { requireStaff } from "../staff-session";
import { isLocale, PanelShell } from "@bita/ui";
import { notFound } from "next/navigation";

export default async function Dashboard({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  await requireStaff(locale);
  return <PanelShell locale={locale} realm="staff" active="dashboard" />;
}
