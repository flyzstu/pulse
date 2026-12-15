/// <reference lib="webworker" />
import { clientsClaim } from "workbox-core";
import { precacheAndRoute, cleanupOutdatedCaches } from "workbox-precaching";
import { registerRoute } from "workbox-routing";
import { CacheFirst, NetworkFirst } from "workbox-strategies";
import { ExpirationPlugin } from "workbox-expiration";

declare const self: ServiceWorkerGlobalScope & {
  __WB_MANIFEST: Array<{ url: string; revision: string | null }>;
};

precacheAndRoute(self.__WB_MANIFEST);
cleanupOutdatedCaches();

// Images: cache-first with a bounded LRU.
registerRoute(
  ({ request }) => request.destination === "image",
  new CacheFirst({
    cacheName: "pulse-images",
    plugins: [new ExpirationPlugin({ maxEntries: 60, maxAgeSeconds: 14 * 24 * 3600 })],
  }),
);

// API GETs: network-first with a 3s timeout. Online always wins (fresh data);
// offline or slow networks fall back to the last synced response so the
// inbox stays readable without connectivity. Excluded: /api/v1/events
// (transient replay pages), /api/v1/session (the auth gate must never be
// served stale — an offline reload would fake a logged-in shell), and any
// ?q= search (keeps search terms out of the disk cache and stops one search
// from flushing the LRU). Same-origin only.
registerRoute(
  ({ url, request }) =>
    request.method === "GET" &&
    url.origin === self.location.origin &&
    url.pathname.startsWith("/api/v1/") &&
    !url.pathname.startsWith("/api/v1/events") &&
    !url.pathname.startsWith("/api/v1/session") &&
    !url.searchParams.has("q"),
  new NetworkFirst({
    cacheName: "pulse-api",
    networkTimeoutSeconds: 3,
    plugins: [new ExpirationPlugin({ maxEntries: 120, maxAgeSeconds: 24 * 3600 })],
  }),
);

self.skipWaiting();
clientsClaim();

/**
 * Realtime state reported per client tab (see providers.tsx). Push
 * suppression may only trust a focused tab that is actually WS-connected —
 * otherwise the in-app delivery the suppression assumes never happens and
 * the message is silently dropped.
 */
const realtimeByClient = new Map<string, boolean>();

self.addEventListener("message", (event: ExtendableMessageEvent) => {
  const sender = (event.source as Client | null)?.id;
  const data = event.data as { type?: string; connected?: boolean } | undefined;
  if (sender && data?.type === "realtime") {
    realtimeByClient.set(sender, data.connected === true);
  }
});

/* ------------------------------- Web Push --------------------------------- */

interface PushPayload {
  /** Contract gap: the push body format is server-defined. Be defensive. */
  message_id?: string;
  messageId?: string;
  title?: string;
  body?: string;
  channel?: string;
}

self.addEventListener("push", (event: PushEvent) => {
  let payload: PushPayload = {};
  try {
    payload = (event.data?.json() ?? {}) as PushPayload;
  } catch {
    payload = { body: event.data?.text() };
  }
  const messageId = payload.message_id ?? payload.messageId;
  event.waitUntil(
    (async () => {
      // Foregrounded app with a live realtime channel: the WebSocket already
      // delivers the message in-app — a system notification would duplicate
      // it. A focused but disconnected tab gets no in-app delivery, so it
      // must not suppress.
      const windows = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
      if (
        payload.channel !== "test" &&
        windows.some((client) => client.focused && realtimeByClient.get(client.id) === true)
      ) {
        return;
      }
      await self.registration.showNotification(payload.title ?? "Pulse", {
        body: payload.body ?? "New message",
        tag: messageId ?? "pulse",
        data: { message_id: messageId },
        icon: "/icons/icon-192.png",
        badge: "/icons/icon-192.png",
      });
    })(),
  );
});

self.addEventListener("notificationclick", (event: NotificationEvent) => {
  event.notification.close();
  const messageId = (event.notification.data as { message_id?: string } | undefined)?.message_id;
  const target = new URL(messageId ? `/inbox/${messageId}` : "/inbox", self.location.origin).toString();

  event.waitUntil(
    (async () => {
      const clientList = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
      for (const client of clientList) {
        const clientUrl = new URL(client.url);
        if (clientUrl.origin === self.location.origin) {
          await client.focus();
          client.postMessage({ type: "navigate", path: messagePath(messageId) });
          return;
        }
      }
      await self.clients.openWindow(target);
    })(),
  );
});

function messagePath(messageId?: string): string {
  return messageId ? `/inbox/${messageId}` : "/inbox";
}
