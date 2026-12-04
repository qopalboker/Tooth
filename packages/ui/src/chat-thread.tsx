"use client";

import { useEffect, useRef, useState, type FormEvent } from "react";
import { useChatLive, type ChatRealm } from "./chat-live";
import { ChatAttachmentPreview, ChatMediaControl, useChatMedia, type ChatAttachment, type ChatDraftFile } from "./chat-media";
import type { Locale } from "./locale";

type Message = {
  id: string;
  seq: number;
  sender_realm: ChatRealm;
  sender_display_name?: string;
  body: string;
  reply_to?: string;
  created_at: string;
  attachments?: ChatAttachment[];
};

type MessagePage = { items: Message[]; next_before?: number; next_after?: number };
type SendInput = { body: string; client_message_id: string; reply_to?: string; attachment_ids?: string[] };
type Outcome = { outcome: "created" | "reopened" | "redirected"; conversation_id: string };

let transferredDraft: { conversation: string; csrf: string; body: string; files: ChatDraftFile[]; until: number } | undefined;

const copy = {
  fa: {
    messages: "پیام‌ها", byPatient: "بیمار", byStaff: "تیم درمان", draft: "متن پیام",
    send: "ارسال پیام", sending: "در حال ارسال…", retry: "تلاش دوباره", older: "پیام‌های قبلی",
    failed: "ارسال پیام کامل نشد. می‌توانید دوباره تلاش کنید.", blocked: "در حال حاضر امکان ارسال پیام نیست.",
    loadFailed: "دریافت پیام‌ها ناموفق بود.", offline: "در حال اتصال دوباره…",
    loading: "در حال دریافت پیام‌ها…", empty: "هنوز پیامی در این گفتگو نیست.",
    reply: "پاسخ به پیام", clearReply: "لغو پاسخ", replyTo: "در پاسخ به",
    redirect: "برای همین موضوع گفتگوی فعالی وجود دارد. پیش‌نویس شما آماده انتقال است.",
    openActive: "رفتن به گفتگوی فعال",
  },
  en: {
    messages: "Messages", byPatient: "Patient", byStaff: "Care team", draft: "Message",
    send: "Send message", sending: "Sending…", retry: "Try again", older: "Older messages",
    failed: "Could not send this message. You can try again.", blocked: "Sending messages is currently unavailable.",
    loadFailed: "Could not load messages.", offline: "Reconnecting…",
    loading: "Loading messages…", empty: "There are no messages in this conversation yet.",
    reply: "Reply to message", clearReply: "Cancel reply", replyTo: "In reply to",
    redirect: "There is an active conversation for this concern. Your draft is ready to transfer.",
    openActive: "Open active conversation",
  },
};

function combineMessages(existing: Message[], incoming: Message[]) {
  const items = new Map(existing.map((item) => [item.id, item]));
  for (const item of incoming) items.set(item.id, item);
  return [...items.values()].sort((first, second) => first.seq - second.seq);
}

async function getMessages(endpoint: string, query: string, signal?: AbortSignal): Promise<MessagePage> {
  const response = await fetch(endpoint + query, { cache: "no-store", signal });
  if (!response.ok) throw new Error("Message history unavailable");
  return response.json() as Promise<MessagePage>;
}

export function ChatThread({
  locale, realm, conversation, csrf, canSend, canUpload = false, onRefresh, onNavigate,
}: {
  locale: Locale; realm: ChatRealm; conversation: string; csrf: string; canSend: boolean;
  canUpload?: boolean; onRefresh: () => void; onNavigate?: (conversation: string) => void;
}) {
  const text = copy[locale];
  const endpoint = "/api/v1/" + realm + "/conversations/" + conversation + "/messages";
  const [messages, setMessages] = useState<Message[]>([]);
  const [historyCursor, setHistoryCursor] = useState(0);
  const [refresh, setRefresh] = useState(0);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [historyFailed, setHistoryFailed] = useState(false);
  const [historyLoaded, setHistoryLoaded] = useState(false);
  const [body, setBody] = useState(() => {
    return transferredDraft?.conversation === conversation && transferredDraft.csrf === csrf && transferredDraft.until > Date.now()
      ? transferredDraft.body : "";
  });
  const upload = useChatMedia({
    realm, conversation, csrf,
    initial: () => canUpload && transferredDraft?.conversation === conversation && transferredDraft.csrf === csrf &&
      transferredDraft.until > Date.now() ? transferredDraft.files : [],
  });
  const [reply, setReply] = useState<Message>();
  const [sending, setSending] = useState(false);
  const [recording, setRecording] = useState(false);
  const [error, setError] = useState<"failed" | "blocked">();
  const [redirect, setRedirect] = useState("");
  const request = useRef<{ input: SendInput; selection: string } | null>(null);
  const newest = useRef(0);
  const composer = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    if (transferredDraft?.conversation === conversation && transferredDraft.csrf === csrf) transferredDraft = undefined;
  }, [conversation, csrf]);

  const live = useChatLive({
    realm, topic: "conversation", resourceID: conversation,
    onReady: () => {
      setRefresh((previous) => previous + 1);
      onRefresh();
    },
    onEvent: (event) => {
      if (event.type === "message.created") setRefresh((previous) => previous + 1);
      if (event.type !== "conversation.read.changed") onRefresh();
    },
  });

  useEffect(() => {
    const controller = new AbortController();
    async function load() {
      try {
        const firstLoad = newest.current === 0;
        let after = newest.current;
        let page: MessagePage;
        const items: Message[] = [];
        do {
          page = await getMessages(endpoint, after ? "?after_seq=" + after : "", controller.signal);
          items.push(...page.items);
          after = page.next_after ?? 0;
        } while (after);
        if (controller.signal.aborted) return;
        if (firstLoad) setHistoryCursor(page.next_before ?? 0);
        newest.current = items.reduce((highest, item) => Math.max(highest, item.seq), Math.max(newest.current, 1));
        setMessages((existing) => combineMessages(existing, items));
        setHistoryFailed(false);
        setHistoryLoaded(true);
      } catch {
        if (!controller.signal.aborted) setHistoryFailed(true);
      }
    }
    void load();
    return () => controller.abort();
  }, [endpoint, refresh]);

  async function older() {
    setLoadingOlder(true);
    try {
      const page = await getMessages(endpoint, "?before_seq=" + historyCursor);
      setMessages((existing) => combineMessages(existing, page.items));
      setHistoryCursor(page.next_before ?? 0);
      setHistoryFailed(false);
    } catch {
      setHistoryFailed(true);
    } finally {
      setLoadingOlder(false);
    }
  }

  async function send(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const draft = body.trim();
    if (!canSend || sending || recording || (!draft && !upload.files.length)) return;
    setSending(true);
    setError(undefined);
    try {
      const selected = upload.files.map((file) => file.key).join();
      if (request.current?.input.body !== draft || request.current.input.reply_to !== reply?.id ||
          request.current.selection !== selected) {
        const ids = await upload.stage();
        if (!ids) return;
        request.current = {
          selection: selected,
          input: {
            body: draft, client_message_id: crypto.randomUUID(),
            ...(reply ? { reply_to: reply.id } : {}),
            ...(ids.length ? { attachment_ids: ids } : {}),
          },
        };
      }
      const { input } = request.current;
      const ack = await live.send(input);
      let result: Outcome;
      if (ack?.error === "account_blocked" || ack?.error === "conversation_closed") {
        setError("blocked");
        onRefresh();
        return;
      }
      if (ack?.error === "attachment_not_ready") {
        request.current = null;
        throw new Error("Attachments need to be prepared again");
      }
      if (ack && !ack.error) {
        result = ack.data as Outcome;
      } else {
        const response = await fetch(endpoint, {
          method: "POST",
          headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": input.client_message_id },
          body: JSON.stringify(input),
        });
        if (!response.ok) {
          const failure = (await response.json()) as { error?: { code: string } };
          if (failure.error?.code === "account_blocked" || failure.error?.code === "conversation_closed") {
            setError("blocked");
            onRefresh();
            return;
          }
          if (failure.error?.code === "attachment_not_ready") request.current = null;
          throw new Error("Send failed");
        }
        result = (await response.json()) as Outcome;
      }
      if (result.outcome === "redirected") {
        setRedirect(result.conversation_id);
        return;
      }
      request.current = null;
      setBody("");
      setReply(undefined);
      upload.clear();
      setRefresh((previous) => previous + 1);
      onRefresh();
    } catch {
      setError("failed");
    } finally {
      setSending(false);
    }
  }

  const messagesByID = new Map(messages.map((message) => [message.id, message]));
  return <section className="space-y-3" data-live-state={live.state}>
    <h3 className="text-lg font-semibold">{text.messages}</h3>
    {live.state === "offline" && <p role="status">{text.offline}</p>}
    {!historyLoaded && !historyFailed && <p role="status">{text.loading}</p>}
    {historyLoaded && !historyFailed && messages.length === 0 && <p>{text.empty}</p>}
    {historyFailed && <div role="alert" className="flex flex-wrap items-center gap-2">
      {text.loadFailed}
      <button className="control focus-ring" onClick={() => {
        if (historyCursor) void older();
        else {
          setHistoryFailed(false);
          setRefresh((previous) => previous + 1);
        }
      }}>{text.retry}</button>
    </div>}
    {historyCursor > 0 && <button className="control focus-ring" disabled={loadingOlder} onClick={() => void older()}>{text.older}</button>}
    {messages.length > 0 && <ul className="chat-history focus-ring space-y-2" tabIndex={0} aria-label={text.messages}>
      {messages.map((message) => {
        const quoted = message.reply_to ? messagesByID.get(message.reply_to) : undefined;
        return <li key={message.id} className={message.sender_realm === realm
          ? "ms-auto max-w-[90%] rounded-lg bg-sage p-3" : "me-auto max-w-[90%] rounded-lg border p-3"}>
          <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
            <span><bdi>{message.sender_realm === "staff" ? (message.sender_display_name || text.byStaff) : text.byPatient}</bdi></span>
            <time dateTime={message.created_at}>{new Date(message.created_at).toLocaleTimeString(locale, {
              hour: "2-digit", minute: "2-digit", timeZone: "Asia/Tehran",
            })}</time>
          </div>
          {quoted && <p className="truncate border-s-2 ps-2 text-sm">
            {text.replyTo} · <bdi>{quoted.body || quoted.attachments?.[0]?.filename}</bdi>
          </p>}
          {message.body && <p className="whitespace-pre-wrap wrap-anywhere" dir="auto">{message.body}</p>}
          {!!message.attachments?.length && <ul className="space-y-2">{message.attachments.map((file) => <li key={file.id}>
            <ChatAttachmentPreview realm={realm} file={file} locale={locale} />
          </li>)}</ul>}
          {canSend && <button className="control focus-ring" type="button" disabled={sending || !!redirect}
            onClick={() => {
              setReply(message);
              composer.current?.focus();
            }}>{text.reply}</button>}
        </li>;
      })}
    </ul>}
    {error && <p role="alert">{text[error]}</p>}
    {redirect && <div className="space-y-2" role="status">
      <p>{text.redirect}</p>
      <button className="control focus-ring" type="button" onClick={() => {
        const files = upload.files.map(({ file, durationMs }) => ({ file, durationMs }));
        const draft = { csrf, conversation: redirect, body, files, until: Date.now() + 60_000 };
        transferredDraft = draft;
        window.setTimeout(() => { if (transferredDraft === draft) transferredDraft = undefined; }, 60_000);
        onNavigate?.(redirect);
      }}>{text.openActive}</button>
    </div>}
    {canSend && !redirect && <form className="chat-composer grid gap-2" onSubmit={(event) => void send(event)}>
      {reply && <div className="flex flex-wrap items-center gap-2">
        <p className="max-w-60 truncate text-sm">{text.replyTo} · <bdi>{reply.body || reply.attachments?.[0]?.filename}</bdi></p>
        <button className="control focus-ring" type="button" disabled={sending} onClick={() => setReply(undefined)}>{text.clearReply}</button>
      </div>}
      <label className="grid gap-1">{text.draft}
        <textarea ref={composer} id="chat-message" className="control focus-ring min-h-20 w-full text-start"
          dir="auto" value={body} maxLength={3000} disabled={sending}
          onChange={(event) => { setError(undefined); setBody(event.target.value); }} />
      </label>
      <button className="control focus-ring justify-self-start" type="submit"
        disabled={sending || recording || (!body.trim() && !upload.files.length)}>{sending ? text.sending : text.send}</button>
      {canUpload && <ChatMediaControl locale={locale} upload={upload} busy={sending} recording={recording} setRecording={setRecording} />}
    </form>}
  </section>;
}
