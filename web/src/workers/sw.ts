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
const readyClients = new Set<string>();
const pendingDeepLinks = new Map<string, { url: string; expiresAt: number }>();

const DEEP_LINK_TTL_MS = 60_000;
const MAX_PENDING_DEEP_LINKS = 50;
const CLIENT_ACK_TIMEOUT_MS = 450;

function prunePendingDeepLinks(now = Date.now()): void {
  for (const [token, entry] of pendingDeepLinks) {
    if (entry.expiresAt <= now) pendingDeepLinks.delete(token);
  }
  while (pendingDeepLinks.size > MAX_PENDING_DEEP_LINKS) {
    const oldest = pendingDeepLinks.keys().next().value;
    if (!oldest) break;
    pendingDeepLinks.delete(oldest);
  }
}

function storePendingDeepLink(url: string): string {
  prunePendingDeepLinks();
  const token =
    typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
      ? crypto.randomUUID()
      : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
  pendingDeepLinks.set(token, { url, expiresAt: Date.now() + DEEP_LINK_TTL_MS });
  return token;
}

self.addEventListener("message", (event: ExtendableMessageEvent) => {
  const sender = (event.source as Client | null)?.id;
  const data = event.data as { type?: string; connected?: boolean; token?: string } | undefined;
  if (!data?.type) return;

  if (sender && data.type === "realtime") {
    realtimeByClient.set(sender, data.connected === true);
  } else if (sender && data.type === "client-ready") {
    readyClients.add(sender);
  } else if (data.type === "consume-open-token") {
    prunePendingDeepLinks();
    const token = typeof data.token === "string" ? data.token : "";
    const entry = token ? pendingDeepLinks.get(token) : undefined;
    if (token) pendingDeepLinks.delete(token);
    event.ports?.[0]?.postMessage({ url: entry ? entry.url : null });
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
  click_url?: string;
}

const CUSTOM_APP_SCHEMES = new Set(["t3code:", "t3code-dev:", "t3code-preview:"]);
const SPA_ROUTE_PREFIXES = ["/inbox", "/overview", "/channels", "/devices", "/settings"];

function isSpaPathname(pathname: string): boolean {
  if (pathname === "/") return true;
  return SPA_ROUTE_PREFIXES.some((prefix) => pathname === prefix || pathname.startsWith(`${prefix}/`));
}

function parseSafeClickURL(raw?: string): URL | null {
  if (!raw || typeof raw !== "string") return null;
  const trimmed = raw.trim();
  if (!trimmed || trimmed.length > 2048 || /[\x00-\x1f\x7f]/.test(trimmed)) return null;
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol === "https:" || parsed.protocol === "http:") {
      return parsed.host ? parsed : null;
    }
    if (CUSTOM_APP_SCHEMES.has(parsed.protocol)) {
      return parsed.host ? parsed : null;
    }
    return null;
  } catch {
    return null;
  }
}

function makeRequestId(): string {
  return typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
    ? crypto.randomUUID()
    : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
}

async function getSameOriginControlledWindows(): Promise<WindowClient[]> {
  const all = await self.clients.matchAll({ type: "window", includeUncontrolled: false });
  const sameOrigin = all.filter((c) => {
    try {
      return new URL(c.url).origin === self.location.origin;
    } catch {
      return false;
    }
  });
  const liveIds = new Set(sameOrigin.map((c) => c.id));
  for (const id of readyClients) {
    if (!liveIds.has(id)) readyClients.delete(id);
  }
  for (const id of realtimeByClient.keys()) {
    if (!liveIds.has(id)) realtimeByClient.delete(id);
  }
  return sameOrigin.sort((a, b) => {
    const readyDiff = Number(readyClients.has(b.id)) - Number(readyClients.has(a.id));
    if (readyDiff !== 0) return readyDiff;
    return Number(b.focused) - Number(a.focused);
  });
}

function postMessageWithAck(client: WindowClient, msg: Record<string, unknown>): Promise<boolean> {
  return new Promise((resolve) => {
    try {
      const channel = new MessageChannel();
      const timer = setTimeout(() => {
        channel.port1.onmessage = null;
        resolve(false);
      }, CLIENT_ACK_TIMEOUT_MS);
      channel.port1.onmessage = (ev: MessageEvent) => {
        clearTimeout(timer);
        channel.port1.onmessage = null;
        resolve(ev.data?.ack === true);
      };
      client.postMessage(msg, [channel.port2]);
    } catch {
      resolve(false);
    }
  });
}

async function focusAndDeliver(clients: WindowClient[], msg: Record<string, unknown>): Promise<boolean> {
  for (const client of clients) {
    try {
      await client.focus();
    } catch {
      // focus() may reject on some browsers; still try delivering or next client.
    }
    if (await postMessageWithAck(client, msg)) {
      return true;
    }
  }
  return false;
}

async function navigateOrOpen(
  clients: WindowClient[],
  targetUrl: string,
  fallbackUrl?: string,
): Promise<void> {
  for (const client of clients) {
    try {
      await client.navigate(targetUrl);
      try {
        await client.focus();
      } catch {
        // ignore focus rejection after navigation
      }
      return;
    } catch {
      // try next window or openWindow
    }
  }
  try {
    await self.clients.openWindow(targetUrl);
    return;
  } catch {
    if (fallbackUrl && fallbackUrl !== targetUrl) {
      try {
        await self.clients.openWindow(fallbackUrl);
      } catch {
        // nothing more we can do inside SW
      }
    }
  }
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
        data: { message_id: messageId, click_url: payload.click_url },
        icon: "/icons/icon-192.png",
        badge: "/icons/icon-192.png",
      });
    })(),
  );
});

self.addEventListener("notificationclick", (event: NotificationEvent) => {
  event.notification.close();
  const data = event.notification.data as { message_id?: string; click_url?: string } | undefined;
  const messageId = data?.message_id;
  const clickUrl = parseSafeClickURL(data?.click_url);
  const fallbackPath = messagePath(messageId);
  const fallbackUrl = new URL(fallbackPath, self.location.origin).toString();
  const requestId = makeRequestId();

  event.waitUntil(
    (async () => {
      // External http(s) URL (e.g. Universal Link https://app.t3.codes/threads/...)
      // opens directly so iOS hands off straight to the target app without first
      // focusing the Pulse PWA. Note: cross-origin openWindow() resolves to null
      // on success; only fall back to the inbox message when it rejects.
      if (clickUrl && (clickUrl.protocol === "https:" || clickUrl.protocol === "http:")) {
        if (clickUrl.origin !== self.location.origin) {
          try {
            await self.clients.openWindow(clickUrl.toString());
            return;
          } catch {
            // Fall through to inbox fallback below.
          }
        } else {
          const sameOriginPath = `${clickUrl.pathname}${clickUrl.search}${clickUrl.hash}`;
          const clients = await getSameOriginControlledWindows();
          if (
            isSpaPathname(clickUrl.pathname) &&
            (await focusAndDeliver(clients, { type: "navigate", id: requestId, path: sameOriginPath }))
          ) {
            return;
          }
          await navigateOrOpen(clients, clickUrl.toString(), fallbackUrl);
          return;
        }
      }

      // Custom URL schemes (e.g. t3code://) cannot be passed to clients.openWindow
      // on iOS Safari SW; relay through a same-origin Pulse window instead.
      if (clickUrl && CUSTOM_APP_SCHEMES.has(clickUrl.protocol)) {
        const clients = await getSameOriginControlledWindows();
        if (
          await focusAndDeliver(clients, {
            type: "open-external",
            id: requestId,
            url: clickUrl.toString(),
            path: fallbackPath,
          })
        ) {
          return;
        }
        // Cold-start / unready fallback: store URL in SW under a one-time token so
        // the deep link never appears in HTTP logs and cannot be forged via URL.
        const token = storePendingDeepLink(clickUrl.toString());
        const relay = new URL(fallbackPath, self.location.origin);
        relay.searchParams.set("open_token", token);
        await navigateOrOpen(clients, relay.toString(), fallbackUrl);
        return;
      }

      const clients = await getSameOriginControlledWindows();
      if (await focusAndDeliver(clients, { type: "navigate", id: requestId, path: fallbackPath })) {
        return;
      }
      await navigateOrOpen(clients, fallbackUrl);
    })(),
  );
});

function messagePath(messageId?: string): string {
  return messageId ? `/inbox/${messageId}` : "/inbox";
}
