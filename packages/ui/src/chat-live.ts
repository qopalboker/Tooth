"use client";

import { useEffect, useEffectEvent, useRef, useState } from "react";

export type ChatRealm = "patient" | "staff";
export type ChatEvent = {
  event_id: string;
  type: string;
  cursor: string;
  data: { conversation_id?: string; request_id?: string; request_type?: "booking" | "reschedule" | "cancel"; seq?: number };
};

type Ack = { type: "ack"; command_id: string; error?: string; data?: unknown };
type LiveState = "connecting" | "ready" | "offline";
type Pending = { finish: (ack: Ack | undefined) => void; timeout: number };
type SendCommand = (data: unknown) => Promise<Ack | undefined>;

export function useChatLive({
  realm, topic, resourceID, enabled = true, onEvent, onReady,
}: {
  realm: ChatRealm; topic: "inbox" | "conversation" | "requests"; resourceID?: string; enabled?: boolean;
  onEvent: (event: ChatEvent) => void; onReady: () => void;
}) {
  const receive = useEffectEvent(onEvent);
  const ready = useEffectEvent(onReady);
  const [state, setState] = useState<LiveState>("connecting");
  const connection = useRef<SendCommand | null>(null);

  useEffect(() => {
    if (!enabled) return;
    let socket: WebSocket | undefined;
    let retry: number | undefined;
    let attempt = 0;
    let cursor = "";
    let disposed = false;
    const pending = new Map<string, Pending>();

    function release() {
      connection.current = null;
      for (const command of pending.values()) {
        window.clearTimeout(command.timeout);
        command.finish(undefined);
      }
      pending.clear();
    }

    function connect() {
      if (disposed || !navigator.onLine || socket) return;
      setState("connecting");
      const protocol = location.protocol === "https:" ? "wss:" : "ws:";
      const client = new WebSocket(protocol + "//" + location.host + "/api/v1/" + realm + "/ws");
      socket = client;
      const commandID = crypto.randomUUID();
      client.onopen = () => client.send(JSON.stringify({
        type: "subscribe", command_id: commandID, topic,
        ...(resourceID ? { resource_id: resourceID } : {}),
        ...(cursor ? { cursor } : {}),
      }));
      client.onmessage = ({ data }) => {
        let message: ChatEvent | Ack;
        try {
          message = JSON.parse(data as string) as ChatEvent | Ack;
        } catch {
          client.close();
          return;
        }
        if ("command_id" in message) {
          if (message.command_id !== commandID) {
            const command = pending.get(message.command_id);
            if (command) {
              window.clearTimeout(command.timeout);
              pending.delete(message.command_id);
              command.finish(message);
            }
            return;
          }
          if (message.error) {
            cursor = "";
            client.close();
            return;
          }
          cursor = (message.data as { cursor: string }).cursor;
          attempt = 0;
          setState("ready");
          connection.current = (input) => new Promise((finish) => {
            if (client.readyState !== WebSocket.OPEN || !resourceID) {
              finish(undefined);
              return;
            }
            const id = crypto.randomUUID();
            const timeout = window.setTimeout(() => {
              pending.delete(id);
              finish(undefined);
            }, 3500);
            pending.set(id, { finish, timeout });
            client.send(JSON.stringify({ type: "message.send", command_id: id, conversation_id: resourceID, data: input }));
          });
          ready();
        } else if (message.event_id && message.cursor) {
          cursor = message.cursor;
          receive(message);
        }
      };
      client.onclose = () => {
        socket = undefined;
        if (disposed) return;
        release();
        setState("offline");
        if (navigator.onLine) {
          const delay = Math.min(800 * 2 ** attempt++, 10_000) + Math.random() * 400;
          retry = window.setTimeout(connect, delay);
        }
      };
    }

    function offline() {
      socket?.close();
      setState("offline");
    }

    function resume() {
      window.clearTimeout(retry);
      connect();
    }

    window.addEventListener("online", resume);
    window.addEventListener("offline", offline);
    if (navigator.onLine) retry = window.setTimeout(connect, 0);
    else retry = window.setTimeout(offline, 0);
    return () => {
      disposed = true;
      window.clearTimeout(retry);
      release();
      socket?.close();
      window.removeEventListener("online", resume);
      window.removeEventListener("offline", offline);
    };
  }, [enabled, realm, resourceID, topic]);

  return { state, send: (data: unknown) => connection.current?.(data) };
}
