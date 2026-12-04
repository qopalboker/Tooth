"use client";

import { ChatThread, ConversationClose, PrivateAttachments, useChatLive, type Locale } from "@bita/ui";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { ConsultationForm } from "../consultation/consultation-form";
import { consultationIssues } from "../consultation/issues";
import type { PatientAccount } from "../../patient-session";

type Conversation = {
  id: string;
  issue_type: keyof typeof consultationIssues;
  title: string;
  status: "active" | "closed";
  version: number;
  description?: string;
  tooth_selection?: "unknown" | "selected";
  tooth_ids?: number[];
  can_send?: boolean;
  last_staff_seq?: number;
  patient_read_seq?: number;
};

type Inbox = { items: Conversation[]; next_cursor?: string };

const copy = {
  fa: {
    list: "گفتگوها", start: "شروع مشاوره رایگان", empty: "گفت‌وگویی برای نمایش وجود ندارد.",
    loading: "در حال دریافت گفتگو…", failed: "دریافت گفتگو ناموفق بود.",
    more: "گفتگوهای قبلی", active: "فعال", closed: "بسته", unknown: "دندان نامشخص",
    markRead: "علامت‌گذاری به‌عنوان خوانده‌شده", readFailed: "ثبت وضعیت خواندن ناموفق بود.",
  },
  en: {
    list: "Conversations", start: "Start a free consultation", empty: "There are no conversations to display.",
    loading: "Loading conversations…", failed: "Could not load the conversation.",
    more: "Older conversations", active: "Active", closed: "Closed", unknown: "Tooth unknown",
    markRead: "Mark as read", readFailed: "Could not update read status.",
  },
};

export function PatientChat({ locale, account, conversationID, start }: {
  locale: Locale; account: PatientAccount; conversationID?: string; start?: boolean;
}) {
  const text = copy[locale];
  const router = useRouter();
  const base = `/${locale}/portal/chat`;
  const showForm = start && account.capabilities.includes("consultation.create");
  const [items, setItems] = useState<Conversation[]>([]);
  const [next, setNext] = useState("");
  const [cursor, setCursor] = useState("");
  const [error, setError] = useState(false);
  const [loading, setLoading] = useState(!showForm);
  const [attempt, setAttempt] = useState(0);
  const [marking, setMarking] = useState(false);
  const [readFailed, setReadFailed] = useState(false);

  function refresh() {
    setCursor("");
    setAttempt((previous) => previous + 1);
  }
  useChatLive({ realm: "patient", topic: "inbox", enabled: !conversationID && !showForm,
    onReady: refresh, onEvent: refresh });

  useEffect(() => {
    if (!conversationID) return;
    function refreshDetail() { setAttempt((previous) => previous + 1); }
    window.addEventListener("focus", refreshDetail);
    return () => window.removeEventListener("focus", refreshDetail);
  }, [conversationID]);

  useEffect(() => {
    if (showForm) return;
    const controller = new AbortController();
    const prefix = "/api/v1/patient/conversations";
    const path = conversationID ? `${prefix}/${encodeURIComponent(conversationID)}`
      : `${prefix}?cursor=${encodeURIComponent(cursor)}`;
    fetch(path, { cache: "no-store", signal: controller.signal }).then(async (response) => {
      if (!response.ok) throw new Error("Conversation request failed");
      const data = (await response.json()) as Conversation | Inbox;
      if (controller.signal.aborted) return;
      if ("items" in data) {
        setItems((current) => cursor ? [...current, ...data.items] : data.items);
        setNext(data.next_cursor ?? "");
      } else {
        setItems([data]);
      }
    }).catch(() => {
      if (!controller.signal.aborted) setError(true);
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false);
    });
    return () => controller.abort();
  }, [attempt, conversationID, cursor, showForm]);

  const title = (item: Conversation) => consultationIssues[item.issue_type]?.[locale === "fa" ? 0 : 1] ?? item.title;
  const item = conversationID ? items[0] : undefined;

  async function markAsRead(id: string, through: number) {
    setMarking(true);
    setReadFailed(false);
    try {
      const response = await fetch(`/api/v1/patient/conversations/${id}/read`, {
        method: "PUT",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": account.csrf_token },
        body: JSON.stringify({ through_seq: through }),
      });
      if (!response.ok) throw new Error("Read receipt failed");
      refresh();
    } catch {
      setReadFailed(true);
    } finally {
      setMarking(false);
    }
  }

  return <section className="space-y-4">
    {showForm || conversationID
      ? <Link className="control focus-ring" href={base}>{text.list}</Link>
      : account.capabilities.includes("consultation.create") && <Link className="control focus-ring" href={`${base}?new=1`}>{text.start}</Link>}
    {showForm && <ConsultationForm locale={locale} authenticatedCSRF={account.csrf_token} />}
    {!showForm && loading && <p role="status">{text.loading}</p>}
    {error && <div role="alert" className="space-y-2">
      <p>{text.failed}</p>
      <button className="control focus-ring" onClick={() => { setError(false); setLoading(true); setAttempt(attempt + 1); }}>
        {locale === "fa" ? "تلاش دوباره" : "Try again"}
      </button>
    </div>}
    {!showForm && !conversationID && <>
      {!loading && !error && !items.length && <p>{text.empty}</p>}
      <ul className="space-y-2">{items.map((entry) => <li key={entry.id}>
        <Link className="control focus-ring flex w-full flex-wrap justify-between gap-2 text-start" href={`${base}/${entry.id}`}>
          <span>{title(entry)}</span><span>{text[entry.status]}</span>
        </Link>
      </li>)}</ul>
      {next && !error && <button className="control focus-ring" disabled={loading} onClick={() => { setLoading(true); setCursor(next); }}>
        {text.more}
      </button>}
    </>}
    {item && <article className="surface space-y-3">
      <h2 className="text-xl font-semibold">{title(item)}</h2>
      {item.can_send && <a className="control focus-ring" href="#chat-message">
        {locale === "fa" ? "نوشتن پیام" : "Write a message"}
      </a>}
      <p>{text[item.status]} · {item.tooth_selection === "unknown" ? text.unknown : <bdi>{item.tooth_ids?.join(", ")}</bdi>}</p>
      {item.description && <p className="whitespace-pre-wrap break-words" dir="auto">{item.description}</p>}
      <PrivateAttachments locale={locale} realm="patient" scope={{ conversationID: item.id }} />
      {(item.last_staff_seq ?? 0) > (item.patient_read_seq ?? 0) &&
        <button className="control focus-ring" type="button" disabled={marking}
          onClick={() => void markAsRead(item.id, item.last_staff_seq ?? 0)}>{text.markRead}</button>}
      {readFailed && <p role="alert">{text.readFailed}</p>}
      {item.can_send && item.status === "active" && <ConversationClose locale={locale} realm="patient"
        id={item.id} csrf={account.csrf_token} version={item.version}
        onChange={(version) => setItems([{ ...item, status: "closed", can_send: false, version }])} />}
      <ChatThread locale={locale} realm="patient" conversation={item.id} csrf={account.csrf_token}
        canSend={!!item.can_send} canUpload onRefresh={refresh} onNavigate={(target) => router.push(`${base}/${target}`)} />
    </article>}
  </section>;
}
