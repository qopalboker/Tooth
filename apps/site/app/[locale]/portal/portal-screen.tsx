import { PanelShell, type Locale, type Tab } from "@bita/ui";
import { requirePatient } from "../../patient-session";
import { PatientChat } from "./patient-chat";
import { PatientSettings } from "./patient-settings";
import { RequestHistory } from "./request-history";

export async function PortalScreen({ locale, tab, conversationID, start }: {
  locale: Locale; tab: Tab; conversationID?: string; start?: boolean;
}) {
  const account = await requirePatient(locale);
  const fa = locale === "fa";
  const canStart = account.capabilities.includes("consultation.create");

  return <PanelShell locale={locale} realm="patient" active={tab}>
    {account.blocked && <p className="rounded-lg bg-sage p-3" role="status">
      {fa ? "حساب شما مسدود است. می‌توانید سوابق خود را مشاهده کنید." : "Your account is blocked. You can still view your history."}
    </p>}
    {tab === "dashboard" && <>
      <p className="font-semibold">{account.first_name} {account.last_name}</p>
      {canStart && <a className="control focus-ring" href={`/${locale}/portal/chat?new=1`}>
        {fa ? "شروع مشاوره رایگان" : "Start a free consultation"}
      </a>}
    </>}
    {tab === "chat" && <PatientChat key={conversationID ?? (start ? "start" : "inbox")}
      locale={locale} account={account} conversationID={conversationID} start={start} />}
    {tab === "requests" && <RequestHistory locale={locale} items={[]} />}
    {tab === "settings" && <PatientSettings locale={locale} account={account} />}
  </PanelShell>;
}
