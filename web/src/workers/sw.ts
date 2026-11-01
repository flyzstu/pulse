/// <reference lib="webworker" />
import { clientsClaim } from "workbox-core";
import { precacheAndRoute, cleanupOutdatedCaches } from "workbox-precaching";
import { registerRoute } from "workbox-routing";
import { CacheFirst } from "workbox-strategies";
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

self.skipWaiting();
clientsClaim();

/* ------------------------------- Web Push --------------------------------- */

interface PushPayload {
  /** Contract gap: the push body format is server-defined. Be defensive. */
  message_id?: string;
  messageId?: string;
  title?: string;
  body?: string;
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
    self.registration.showNotification(payload.title ?? "Pulse", {
      body: payload.body ?? "New message",
      tag: messageId ?? "pulse",
      data: { message_id: messageId },
      icon: "/icons/icon-192.png",
      badge: "/icons/icon-192.png",
    }),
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
