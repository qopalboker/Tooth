import { isLocale, tabs, type Tab } from "@bita/ui";
import { notFound } from "next/navigation";
import { ConversationAssignment } from "../../conversation-assignment";
import { StaffChat, StaffChatUnavailable } from "../../staff-chat";
import { StaffLogout } from "../../staff-logout";
import { StaffScreen } from "../../staff-screen";
import { requireStaff } from "../../staff-session";

const subpages = tabs.filter((tab) => tab !== "dashboard");
function isSubpage(value: string): value is Tab {
  return subpages.some((tab) => tab === value);
}

export const dynamicParams = false;
export function generateStaticParams() {
  return subpages.map((tab) => ({ tab }));
}

export default async function PanelPage({ params }: { params: Promise<{ locale: string; tab: string }> }) {
  const { locale, tab } = await params;
  if (!isLocale(locale) || !isSubpage(tab)) notFound();
  const account = await requireStaff(locale);
  const fa = locale === "fa";

  return <StaffScreen locale={locale} account={account} tab={tab}>
    {tab === "chat" && (account.capabilities.includes("conversation.read")
      ? <StaffChat locale={locale} csrf={account.csrf_token} canClose={account.capabilities.includes("conversation.close")} />
      : <div className="space-y-4">
        <StaffChatUnavailable locale={locale} />
        {account.capabilities.includes("conversation.assign") && <ConversationAssignment locale={locale} csrf={account.csrf_token} />}
      </div>)}
    {tab === "requests" && <p>{fa ? "درخواستی برای نمایش وجود ندارد." : "There are no requests to display."}</p>}
    {tab === "settings" && <StaffLogout locale={locale} csrf={account.csrf_token} />}
  </StaffScreen>;
}
