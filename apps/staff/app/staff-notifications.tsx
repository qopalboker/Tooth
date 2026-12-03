"use client";

import { useChatLive, type Locale } from "@bita/ui";
import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { inboxUpdated } from "./staff-chat";

type ConversationNotice = {
  id: string;
  type: "conversation.created" | "conversation.reopened";
  conversation_id: string;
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
  },
  en: {
    label: "Notifications",
    enable: "Enable browser notifications",
    empty: "No notifications yet.",
    unavailable: "Could not load notifications.",
    loading: "Loading notifications…",
    "conversation.created": "New consultation",
    "conversation.reopened": "Conversation reopened",
  },
};

export function StaffConversationAlerts({ locale, csrf }: { locale: Locale; csrf: string }) {
  const copy = text[locale];
  const [items, setItems] = useState<ConversationNotice[]>();
  const [failed, setFailed] = useState(false);
  const [permission, setPermission] = useState<NotificationPermission>();
  const request = useRef<AbortController | null>(null);
  const lastBrowserEvent = useRef("");
  const conversationPath = (id: string) => `/${locale}/chat/${id}`;

  const refresh = useCallback(async () => {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    try {
      const response = await fetch(endpoint, { cache: "no-store", signal: controller.signal });
      if (!response.ok) throw new Error("Notification list unavailable");
      const data = await response.json() as { items: ConversationNotice[] };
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

  useChatLive({
    realm: "staff", topic: "inbox",
    onReady: () => {
      window.dispatchEvent(new Event(inboxUpdated));
      void refresh();
    },
    onEvent: (event) => {
      window.dispatchEvent(new Event(inboxUpdated));
      const id = event.data.conversation_id;
      if (!id || (event.type !== "conversation.created" && event.type !== "conversation.reopened")) return;
      void refresh();
      if (window.Notification?.permission !== "granted" || lastBrowserEvent.current === event.event_id) return;
      lastBrowserEvent.current = event.event_id;
      try {
        const notice = new Notification(copy[event.type], { tag: event.event_id });
        notice.onclick = () => {
          notice.close();
          window.focus();
          markRead(event.event_id);
          window.location.assign(conversationPath(id));
        };
      } catch {
        // The panel remains usable where browsing contexts cannot show system notifications.
      }
    },
  });

  const unread = items?.filter((item) => !item.read_at).length ?? 0;
  return <>
    {permission === "default" && (
      <button type="button" className="control focus-ring" onClick={() => {
        void Notification.requestPermission().then(setPermission).catch(() => undefined);
      }}>{copy.enable}</button>
    )}
    <details className="relative">
      <summary className="control focus-ring cursor-pointer">{copy.label}{unread > 0 && ` (${unread})`}</summary>
      <div className="surface absolute end-0 z-10 mt-2 max-h-80 w-60 max-w-[85vw] space-y-3 overflow-y-auto p-3">
        {!items && <p role="status">{failed ? copy.unavailable : copy.loading}</p>}
        {items?.length === 0 && <p>{failed ? copy.unavailable : copy.empty}</p>}
        {!!items?.length && <ul className="space-y-2">{items.map((item) => (
          <li key={item.id}>
            <Link className={`control focus-ring w-full ${item.read_at ? "" : "font-semibold"}`}
              href={conversationPath(item.conversation_id)} onClick={() => markRead(item.id)}>
              {copy[item.type]}
            </Link>
          </li>
        ))}</ul>}
      </div>
    </details>
  </>;
}
