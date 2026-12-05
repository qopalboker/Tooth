import type { ReactNode } from "react";
import { LanguagePicker } from "./language-picker";
import type { Locale } from "./locale";

export { LanguagePicker };
export { ConversationClose } from "./conversation-close";
export { ChatThread } from "./chat-thread";
export { useChatLive, type ChatEvent } from "./chat-live";
export { PrivateAttachments } from "./private-attachments";
export { PageNotFound, pageNotFoundTitle } from "./page-not-found";

export { isLocale, localeRedirect, localeCookie, locales, type Locale } from "./locale";

export const tabs = ["dashboard", "chat", "requests", "settings"] as const;
export type Tab = (typeof tabs)[number];

const copy = {
  fa: {
    brand: "بیتا اندودنتیکس", patient: "پنل بیمار", staff: "پنل کارکنان", home: "خانه",
    panelNav: "ناوبری پنل", dashboard: "داشبورد", chat: "چت", requests: "درخواست‌ها", settings: "تنظیمات",
  },
  en: {
    brand: "BITA Endodontics", patient: "Patient portal", staff: "Staff panel", home: "Home",
    panelNav: "Panel navigation", dashboard: "Dashboard", chat: "Chat", requests: "Requests", settings: "Settings",
  },
};

export function PageHeading({ children }: { children: ReactNode }) {
  return <h1 className="text-2xl font-semibold leading-tight sm:text-4xl">{children}</h1>;
}

export function PublicShell({ locale }: { locale: Locale }) {
  const text = copy[locale];
  return (
    <div className="page-frame">
      <header className="top-bar">
        <a className="focus-ring font-semibold" href={`/${locale}`}>{text.brand}</a>
        <div className="flex flex-wrap items-center gap-2">
          <a className="focus-ring control" href={`/${locale}/portal`}>{text.patient}</a>
          <LanguagePicker locale={locale} path="" />
        </div>
      </header>
      <main className="surface min-h-[40vh] content-start">
        <PageHeading>{text.brand}</PageHeading>
      </main>
    </div>
  );
}

export function PanelShell({ locale, realm, active, children, headerExtras, chatBadge, localePath }: {
  locale: Locale;
  realm: "patient" | "staff";
  active: Tab;
  children?: ReactNode;
  headerExtras?: ReactNode;
  chatBadge?: ReactNode;
  localePath?: string;
}) {
  const text = copy[locale];
  const base = realm === "patient" ? "/portal" : "";
  const path = active === "dashboard" ? base : `${base}/${active}`;
  return (
    <div className="page-frame">
      <header className="top-bar panel-header">
        <span className="font-semibold">{text[realm]}</span>
        <div className="flex flex-wrap items-center gap-2">
          {headerExtras}
          {realm === "patient" && (
            <a className="focus-ring control" href={`/${locale}`}>{text.home}</a>
          )}
          <LanguagePicker locale={locale} path={localePath ?? path} />
        </div>
      </header>
      <div className="panel-layout">
        <nav className="surface panel-tabs" aria-label={text.panelNav}>
          {tabs.map((tab) => (
            <a className="focus-ring tab" key={tab} aria-current={tab === active ? "page" : undefined}
              href={`/${locale}${base}${tab === "dashboard" ? "" : `/${tab}`}`}>
              {text[tab]}{tab === "chat" && chatBadge}
            </a>
          ))}
        </nav>
        <main className="surface panel-content">
          <PageHeading>{text[active]}</PageHeading>
          {children && <div className="mt-5 space-y-5">{children}</div>}
        </main>
      </div>
    </div>
  );
}
export { VisitSlotPicker } from "./visit-slot-picker";
export { NoShowFollowUps, type NoShowPage } from "./no-show-followups";
export { RequestHistoryFilters, requestDateFilters, type RequestPage } from "./request-history-filters";
