import { isLocale, PublicShell } from "@bita/ui";
import { notFound } from "next/navigation";

export default async function Site({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  return <PublicShell locale={locale} />;
}
