import type { PermKey, PushReasonKey } from "@/types";

/**
 * Web Push front-end (background/system notifications) — distinct from the
 * WebSocket live channel (foreground sync).
 *
 * Flow per contract: GET /push/vapid-public-key → pushManager.subscribe
 * → POST /push/subscriptions { device_id, subscription }.
 * Actual subscription bookkeeping lives in PushService (src/push/service.ts).
 */

export function detectCapability(): {
  supported: boolean;
  pushAvailable: boolean;
  permission: PermKey;
  reasonKey?: PushReasonKey;
} {
  const secure = window.isSecureContext;
  const swSupported = "serviceWorker" in navigator;
  const pushSupported = "PushManager" in window;
  const notificationsSupported = "Notification" in window;

  const permission: PermKey = notificationsSupported
    ? (Notification.permission as PermKey)
    : "unsupported";

  if (!notificationsSupported || !swSupported || !pushSupported) {
    return { supported: false, pushAvailable: false, permission, reasonKey: "noSupport" };
  }
  if (!secure) {
    return { supported: false, pushAvailable: false, permission, reasonKey: "https" };
  }
  return { supported: true, pushAvailable: true, permission };
}

/** True inside an installed PWA window (iOS only delivers push there). */
export function isStandalone(): boolean {
  return (
    window.matchMedia("(display-mode: standalone)").matches ||
    (window.navigator as unknown as { standalone?: boolean }).standalone === true
  );
}

export function isIOS(): boolean {
  const ua = navigator.userAgent;
  return (
    /iPad|iPhone|iPod/.test(ua) ||
    (ua.includes("Macintosh") && ((navigator as unknown as { maxTouchPoints?: number }).maxTouchPoints ?? 0) > 1)
  );
}

export function permissionKey(): PermKey {
  return "Notification" in window ? (Notification.permission as PermKey) : "unsupported";
}
