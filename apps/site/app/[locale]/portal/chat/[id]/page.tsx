import { isLocale } from "@bita/ui";
import { notFound } from "next/navigation";
import { PortalScreen } from "../../portal-screen";

export default async function ConversationPage({ params }: { params: Promise<{ locale: string; id: string }> }) {
  const { locale, id } = await params;
  if (!isLocale(locale) || !/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/.test(id)) notFound();
  return <PortalScreen locale={locale} tab="chat" conversationID={id} />;
}
