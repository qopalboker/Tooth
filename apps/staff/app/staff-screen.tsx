import { PanelShell, type Locale, type Tab } from "@bita/ui";
import type { ReactNode } from "react";
import type { StaffAccount } from "./staff-session";
import { StaffChatBadge } from "./staff-chat";
import { StaffAlerts } from "./staff-notifications";
import { TehranClock } from "./tehran-clock";

export type StaffRole = StaffAccount["role"];

const roles = {
  fa: { doctor: "پزشک", assistant: "دستیار", secretary: "منشی", superadmin: "سوپرادمین" },
  en: { doctor: "Doctor", assistant: "Assistant", secretary: "Secretary", superadmin: "Superadmin" },
};

export function staffRoleName(locale: Locale, role: StaffRole) {
  return roles[locale][role];
}

export function StaffScreen({ locale, tab, account, children, localePath }: {
  locale: Locale; tab: Tab; account: StaffAccount; children?: ReactNode; localePath?: string;
}) {
  const canReadChat = account.capabilities.includes("conversation.read");
  const canManageAppointments = account.capabilities.includes("appointment.manage");
  const toolbar = <>
    <span className="font-medium">{staffRoleName(locale,account.role)}</span>
    {account.role !== "superadmin" && <TehranClock locale={locale} initial={new Date().toISOString()} />}
    {(canReadChat || canManageAppointments) && <StaffAlerts locale={locale} csrf={account.csrf_token}
      chat={canReadChat} appointments={canManageAppointments} />}
  </>;

  return <PanelShell locale={locale} realm="staff" active={tab} headerExtras={toolbar} localePath={localePath}
    chatBadge={canReadChat && <StaffChatBadge locale={locale} />}>
    {children}
  </PanelShell>;
}
