"use client";

import { useChatLive, type Locale } from "@bita/ui";
import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { inboxUpdated } from "./staff-chat";

type RequestType = "booking" | "reschedule" | "cancel";
type StaffNotice = {
  id: string;
  type: "conversation.created" | "conversation.reopened" | "appointment_request.changed";
  conversation_id?: string;
  request_id?: string;
  request_type?: RequestType;
  read_at?: string;
};

const endpoint = "/api/v1/staff/notifications";
const text = {
  fa: {
    label: "اعلان‌ها",
    enable: "فعال‌کردن اعلان مرورگر",
    empty: "اعلانی برای نمایش وجود ندارد.",
    unavailable: "دریافت اعلان‌ها ممکن نشد.",
    loading: "در حال دریافت اعلان‌ها…",
    "conversation.created": "مشاوره جدید",
    "conversation.reopened": "بازگشایی گفتگو",
    booking: "درخواست رزرو جدید", reschedule: "درخواست تغییر ساعت", cancel: "درخواست لغو نوبت",
  },
  en: {
    label: "Notifications",
    enable: "Enable browser notifications",
    empty: "No notifications yet.",
    unavailable: "Could not load notifications.",
    loading: "Loading notifications…",
    "conversation.created": "New consultation",
    "conversation.reopened": "Conversation reopened",
    booking: "New booking request", reschedule: "Reschedule request", cancel: "Cancellation request",
  },
};

export function StaffAlerts({ locale, csrf, chat, appointments }: {
  locale: Locale; csrf: string; chat: boolean; appointments: boolean;
}) {
  const copy = text[locale];
  const [items, setItems] = useState<StaffNotice[]>();
  const [failed, setFailed] = useState(false);
  const [permission, setPermission] = useState<NotificationPermission>();
  const request = useRef<AbortController | null>(null);
  const browserEvents = useRef(new Set<string>());
  function destination(item: StaffNotice) {
    if (item.type === "appointment_request.changed" && item.request_type && item.request_id) {
      return `/${locale}/requests?focus=${item.request_id}&type=${item.request_type}#request-${item.request_id}`;
    }
    return item.conversation_id ? `/${locale}/chat/${item.conversation_id}` : "";
  }
  function title(item: StaffNotice) {
    return item.type === "appointment_request.changed"
      ? item.request_type && copy[item.request_type] : copy[item.type];
  }

  const refresh = useCallback(async () => {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    try {
      const response = await fetch(endpoint, { cache: "no-store", signal: controller.signal });
      if (!response.ok) throw new Error("Notification list unavailable");
      const data = await response.json() as { items: StaffNotice[] };
      if (controller.signal.aborted) return;
      setItems(data.items);
      setFailed(false);
    } catch {
      if (!controller.signal.aborted) setFailed(true);
    }
  }, []);

  useEffect(() => {
    function syncPermission() {
      setPermission(window.Notification?.permission);
    }
    function refreshOnFocus() {
      syncPermission();
      void refresh();
    }
    // Permission belongs to the browser. Read it after hydration.
    const initial = window.setTimeout(refreshOnFocus, 0);
    window.addEventListener("focus", refreshOnFocus);
    return () => {
      request.current?.abort();
      window.clearTimeout(initial);
      window.removeEventListener("focus", refreshOnFocus);
    };
  }, [refresh]);

  function markRead(id: string) {
    void fetch(`${endpoint}/${id}/read`, {
      method: "PUT", headers: { "X-CSRF-Token": csrf }, keepalive: true,
    }).then((response) => {
      if (response.ok) void refresh();
    }).catch(() => undefined);
  }

  function receive(item: StaffNotice) {
    const href = destination(item);
    const label = title(item);
    if (!href || !label) return;
    void refresh();
    const seen = browserEvents.current;
    if (window.Notification?.permission !== "granted" || seen.has(item.id)) return;
    if (seen.size >= 256) {
      const first = seen.values().next().value;
      if (first) seen.delete(first);
    }
    seen.add(item.id);
    try {
      const notice = new Notification(label, { tag: item.id });
      notice.onclick = () => {
        notice.close();
        window.focus();
        markRead(item.id);
        window.location.assign(href);
      };
    } catch {
      // The panel remains usable where browsing contexts cannot show system notifications.
    }
  }

  useChatLive({
    realm: "staff", topic: "inbox", enabled: chat,
    onReady: () => { window.dispatchEvent(new Event(inboxUpdated)); void refresh(); },
    onEvent: (event) => {
      window.dispatchEvent(new Event(inboxUpdated));
      if (event.type !== "conversation.created" && event.type !== "conversation.reopened") return;
      receive({ id: event.event_id, type: event.type, conversation_id: event.data.conversation_id });
    },
  });
  useChatLive({
    realm: "staff", topic: "requests", enabled: appointments,
    onReady: () => void refresh(),
    onEvent: (event) => {
      if (event.type !== "appointment_request.changed" || !event.data.request_type) return;
      receive({ id: event.event_id, type: event.type, request_id: event.data.request_id, request_type: event.data.request_type });
    },
  });

  const unread = items?.filter((item) => !item.read_at).length ?? 0;
  return <>
    {permission === "default" && (
      <button type="button" className="control focus-ring" onClick={() => {
        void Notification.requestPermission().then(setPermission).catch(() => undefined);
      }}>{copy.enable}</button>
    )}
    <details className="staff-notifications" onKeyDown={(event) => {
      if (event.key !== "Escape" || !event.currentTarget.open) return;
      event.preventDefault();
      event.currentTarget.open = false;
      event.currentTarget.querySelector("summary")?.focus();
    }}>
      <summary className="control focus-ring cursor-pointer">{copy.label}{unread > 0 && ` (${unread})`}</summary>
      <div className="surface staff-notifications-popover space-y-3 overflow-y-auto p-3">
        {!items && <p role="status">{failed ? copy.unavailable : copy.loading}</p>}
        {items?.length === 0 && <p>{failed ? copy.unavailable : copy.empty}</p>}
        {!!items?.length && <ul className="space-y-2">{items.map((item) => (
          <li key={item.id}>
            <Link className={`control focus-ring w-full ${item.read_at ? "" : "font-semibold"}`}
              href={destination(item)} onClick={() => markRead(item.id)}>
              {title(item)}
            </Link>
          </li>
        ))}</ul>}
      </div>
    </details>
  </>;
}
