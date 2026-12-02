"use client";

import { ChatThread, ConversationClose, PrivateAttachments, useChatLive, type Locale } from "@bita/ui";
import Link from "next/link";
import { useEffect, useState } from "react";
import { ConversationAssignment } from "./conversation-assignment";
import { VisitEligibility } from "./visit-eligibility";

type Conversation = {
  id: string;
  title: string;
  status: "active" | "closed";
  version: number;
  patient_id: string;
  description?: string;
  tooth_selection?: "unknown" | "selected";
  tooth_ids?: number[];
  last_patient_seq?: number;
  unread?: boolean;
  assignee_id?: string;
  assignee_name?: string;
  can_send?: boolean;
};

const copy = {
  fa: {
    list: "صندوق گفتگو", active: "فعال", closed: "بسته", all: "همه وضعیت‌ها", filter: "وضعیت گفتگو",
    search: "جست‌وجوی عنوان", apply: "اعمال فیلتر", unread: "خوانده‌نشده", onlyUnread: "فقط خوانده‌نشده",
    markRead: "علامت‌گذاری به‌عنوان خوانده‌شده", more: "گفتگوهای قبلی", record: "پرونده بیمار",
    denied: "دسترسی به محتوای گفتگو برای حساب شما فعال نیست.", empty: "گفت‌وگویی برای نمایش وجود ندارد.",
    failed: "دریافت گفتگو ناموفق بود.", readFailed: "ثبت وضعیت خواندن ناموفق بود.",
    loading: "در حال دریافت گفتگو…", unknown: "دندان نامشخص", retry: "تلاش دوباره",
    assignee: "مسئول اصلی", unassigned: "تعیین نشده",
  },
  en: {
    list: "Inbox", active: "Active", closed: "Closed", all: "All statuses", filter: "Conversation status",
    search: "Search by title", apply: "Apply filters", unread: "Unread", onlyUnread: "Unread only",
    markRead: "Mark as read", more: "Older conversations", record: "Patient record",
    denied: "This account does not have access to chat content.", empty: "There are no conversations to display.",
    failed: "Could not load the conversation.", readFailed: "Could not update read status.",
    loading: "Loading conversations…", unknown: "Tooth unknown", retry: "Try again",
    assignee: "Primary assignee", unassigned: "Unassigned",
  },
};

const endpoint = "/api/v1/staff/conversations";
const changed = "bita:conversation-read";
const inboxUpdated = "bita:inbox-updated";
const emptyFilter = { status: "", q: "", unread: false };

export function StaffChatBadge({ locale }: { locale: Locale }) {
  const [count, setCount] = useState(0);
  useChatLive({
    realm: "staff", topic: "inbox",
    onReady: () => window.dispatchEvent(new Event(inboxUpdated)),
    onEvent: () => window.dispatchEvent(new Event(inboxUpdated)),
  });
  useEffect(() => {
    let request: AbortController | undefined;
    function load() {
      request?.abort();
      const controller = new AbortController();
      request = controller;
      fetch(`${endpoint}/unread-count`, { cache: "no-store", signal: controller.signal }).then(async (response) => {
        if (!response.ok) return;
        const data = (await response.json()) as { unread_conversations: number };
        if (!controller.signal.aborted) setCount(data.unread_conversations);
      }).catch(() => undefined);
    }
    load();
    window.addEventListener("focus", load);
    window.addEventListener(changed, load);
    window.addEventListener(inboxUpdated, load);
    return () => {
      request?.abort();
      window.removeEventListener("focus", load);
      window.removeEventListener(changed, load);
      window.removeEventListener(inboxUpdated, load);
    };
  }, []);
  if (!count) return null;
  const label = locale === "fa" ? "گفتگوی خوانده‌نشده" : "unread conversations";
  return <span className="ms-1 rounded-full bg-sage px-2 text-sm" aria-label={`${count} ${label}`}>{count}</span>;
}

export function StaffChat({ locale, csrf, canClose, canAssign, canReadRecord, canReply, canUpload, patientID, conversationID, visitActorID }: {
  locale: Locale; csrf: string; canClose: boolean; canAssign?: boolean; canReadRecord?: boolean;
  canReply?: boolean; canUpload?: boolean; patientID?: string; conversationID?: string; visitActorID?: string;
}) {
  const text = copy[locale];
  const base = `/${locale}/chat`;
  const [filters, setFilters] = useState(emptyFilter);
  const [activeFilter, setActiveFilter] = useState(emptyFilter);
  const [rows, setRows] = useState<Conversation[]>([]);
  const [cursor, setCursor] = useState("");
  const [next, setNext] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  const [marking, setMarking] = useState(false);

  useEffect(() => {
    if (conversationID) return;
    function refreshInbox() {
      setCursor("");
      setAttempt((previous) => previous + 1);
    }
    window.addEventListener(inboxUpdated, refreshInbox);
    return () => window.removeEventListener(inboxUpdated, refreshInbox);
  }, [conversationID]);

  useEffect(() => {
    const controller = new AbortController();
    const params = new URLSearchParams({ status: activeFilter.status, q: activeFilter.q,
      unread: String(activeFilter.unread), cursor, patient_id: patientID ?? "" });
    const path = conversationID ? `${endpoint}/${conversationID}` : `${endpoint}?${params}`;
    fetch(path, { cache: "no-store", signal: controller.signal }).then(async (response) => {
      if (!response.ok) throw new Error("Inbox request failed");
      const data = (await response.json()) as Conversation | { items: Conversation[]; next_cursor?: string };
      if (controller.signal.aborted) return;
      if ("items" in data) {
        setRows((current) => cursor ? [...current, ...data.items] : data.items);
        setNext(data.next_cursor ?? "");
      } else {
        setRows([data]);
      }
    }).catch(() => {
      if (!controller.signal.aborted) setError(text.failed);
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false);
    });
    return () => controller.abort();
  }, [activeFilter, attempt, conversationID, cursor, patientID, text.failed]);

  const current = conversationID ? rows[0] : undefined;

  async function markAsRead(item: Conversation) {
    if (marking || !item.last_patient_seq) return;
    setMarking(true);
    setError("");
    try {
      const response = await fetch(`${endpoint}/${item.id}/read`, {
        method: "PUT",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
        body: JSON.stringify({ through_seq: item.last_patient_seq }),
      });
      if (!response.ok) throw new Error("Read receipt failed");
      setRows((previous) => previous.map((entry) => entry.id === item.id ? { ...entry, unread: false } : entry));
      window.dispatchEvent(new Event(changed));
    } catch {
      setError(text.readFailed);
    } finally {
      setMarking(false);
    }
  }

  return <section className="space-y-4">
    {conversationID ? <Link className="control focus-ring" href={base}>{text.list}</Link> :
      <form className="flex flex-wrap items-end gap-3" onSubmit={(event) => {
        event.preventDefault();
        setRows([]);
        setCursor("");
        setError("");
        setLoading(true);
        setActiveFilter({ ...filters });
      }}>
        <label className="grid gap-1">{text.search}
          <input className="control focus-ring w-full" value={filters.q} maxLength={80}
            onChange={(event) => setFilters({ ...filters, q: event.target.value })} />
        </label>
        <label className="grid gap-1">{text.filter}
          <select className="control focus-ring" value={filters.status}
            onChange={(event) => setFilters({ ...filters, status: event.target.value })}>
            <option value="">{text.all}</option>
            <option value="active">{text.active}</option>
            <option value="closed">{text.closed}</option>
          </select>
        </label>
        <label className="control gap-2">
          <input type="checkbox" checked={filters.unread}
            onChange={(event) => setFilters({ ...filters, unread: event.target.checked })} />
          {text.onlyUnread}
        </label>
        <button className="control focus-ring" type="submit">{text.apply}</button>
      </form>}
    {loading && <p role="status">{text.loading}</p>}
    {error && <div role="alert" className="space-y-2">
      <p>{error}</p>
      {error === text.failed && <button className="control focus-ring" onClick={() => {
        setError(""); setLoading(true); setAttempt(attempt + 1);
      }}>{text.retry}</button>}
    </div>}
    {!conversationID && <>
      {!loading && !error && !rows.length && <p>{text.empty}</p>}
      <ul className="space-y-2">{rows.map((entry) => <li key={entry.id}>
        <Link className="control focus-ring flex w-full flex-wrap justify-between gap-2 text-start" href={`${base}/${entry.id}`}>
          <bdi>{entry.title}</bdi><span>{entry.unread ? `${text.unread} · ` : ""}{text[entry.status]}</span>
          <span className="w-full text-sm">{text.assignee} · <bdi>{entry.assignee_name ?? text.unassigned}</bdi></span>
        </Link>
      </li>)}</ul>
      {next && !error && <button className="control focus-ring" disabled={loading} onClick={() => {
        setLoading(true); setCursor(next);
      }}>{text.more}</button>}
    </>}
    {current && <article className="surface space-y-3">
      <h2 className="text-xl font-semibold"><bdi>{current.title}</bdi></h2>
      <p>{text[current.status]} · {current.tooth_selection === "unknown" ? text.unknown : <bdi>{current.tooth_ids?.join(", ")}</bdi>}</p>
      <p>{text.assignee} · <bdi>{current.assignee_name ?? text.unassigned}</bdi></p>
      {canAssign && <ConversationAssignment locale={locale} csrf={csrf} conversationID={current.id}
        assigneeID={current.assignee_id} onChange={() => setAttempt((previous) => previous + 1)} />}
      {visitActorID && <VisitEligibility key={current.id} locale={locale} id={current.id} version={current.version}
        actorID={visitActorID} csrf={csrf} onChange={() => setAttempt((previous) => previous + 1)} />}
      {current.description && <p className="whitespace-pre-wrap break-words" dir="auto">{current.description}</p>}
      <PrivateAttachments locale={locale} realm="staff" scope={{ conversationID: current.id }} />
      {canReadRecord && <Link className="control focus-ring" href={`/${locale}/patients/${current.patient_id}`}>{text.record}</Link>}
      {current.unread && <button className="control focus-ring" disabled={marking} onClick={() => void markAsRead(current)}>
        {text.markRead}
      </button>}
      {canClose && current.status === "active" && <ConversationClose locale={locale} realm="staff"
        id={current.id} csrf={csrf} version={current.version}
        onChange={(version) => setRows((entries) => entries.map((entry) => entry.id === current.id
          ? { ...entry, status: "closed", can_send: false, version } : entry))} />}
      <ChatThread locale={locale} realm="staff" conversation={current.id} csrf={csrf}
        canSend={!!canReply && !!current.can_send} canUpload={canUpload} onRefresh={() => setAttempt((previous) => previous + 1)} />
    </article>}
  </section>;
}

export function StaffChatUnavailable({ locale }: { locale: Locale }) {
  return <p>{copy[locale].denied}</p>;
}
