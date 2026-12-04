import { isLocale } from "@bita/ui";
import { notFound } from "next/navigation";
import { StaffChat } from "../../../staff-chat";
import { StaffScreen } from "../../../staff-screen";
import { requireStaff } from "../../../staff-session";

export default async function StaffConversationPage({ params }: { params: Promise<{ locale: string; id: string }> }) {
  const { locale, id } = await params;
  if (!isLocale(locale) || !/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/.test(id)) notFound();
  const account = await requireStaff(locale);
  if (!account.capabilities.includes("conversation.read")) notFound();
  return <StaffScreen locale={locale} account={account} tab="chat" localePath={`/chat/${id}`}>
    <StaffChat locale={locale} csrf={account.csrf_token} conversationID={id}
      visitActorID={account.capabilities.includes("visit.mark") ? account.id : undefined}
      canAssign={account.capabilities.includes("conversation.assign")}
      canReply={account.capabilities.includes("message.send")}
      canUpload={account.capabilities.includes("attachment.upload")}
      canReadRecord={account.capabilities.includes("patient.block")}
      canClose={account.capabilities.includes("conversation.close")} />
  </StaffScreen>;
}
