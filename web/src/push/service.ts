import { useQueryClient } from "@tanstack/react-query";
import { getVapidPublicKey } from "@/api/push";
import { detectPlatform, getInstallationId, registerDevice } from "@/api/devices";
import { deletePushSubscription, listPushSubscriptions } from "@/api/push";
import { queryKeys } from "@/api/hooks";
import { ensureServiceWorker } from "./sw";
import { permissionKey } from "./capability";
import type { PermKey } from "@/types";
import type { PushSubscriptionPayload } from "@/api/push";

/**
 * Orchestrates the Web Push lifecycle against the contract:
 *   ensure service worker → ensure permission → subscribe with the server's
 *   VAPID public key → upsert with the registered device_id.
 * Unsubscribe finds our subscription by endpoint and deletes it server-side.
 */
export type SubscribeFailure =
  | "permission"
  | "sw-not-ready"
  | "vapid-unavailable"
  | "device-not-registered"
  | "subscribe-failed";

export function usePushFlow() {
  const qc = useQueryClient();

  const subscribe = async (): Promise<{ ok: boolean; reason?: SubscribeFailure }> => {
    // "default" means the user was never asked: request now. This must run in
    // the click's user-activation window — subscribePush is a button handler,
    // which is exactly where browsers allow the permission prompt.
    let permission = permissionKey();
    if (permission === "default") {
      try {
        permission = (await Notification.requestPermission()) as PermKey;
      } catch {
        return { ok: false, reason: "permission" };
      }
    }
    if (permission !== "granted") {
      return { ok: false, reason: "permission" };
    }
    const registration = await ensureServiceWorker();
    if (!registration?.pushManager) {
      return { ok: false, reason: "sw-not-ready" };
    }

    let publicKey: string;
    try {
      publicKey = await getVapidPublicKey();
    } catch {
      return { ok: false, reason: "vapid-unavailable" };
    }

    // The push subscription is bound to the registered device. Register on
    // demand (idempotent by installation_id) so users who never opened the
    // Devices page can still subscribe.
    const installationId = getInstallationId();
    let deviceId: string | null = null;
    try {
      const { listDevices } = await import("@/api/devices");
      const devices = await listDevices();
      deviceId = devices.find((d) => d.installation_id === installationId)?.id ?? null;
      if (!deviceId) {
        const created = await registerDevice({
          installation_id: installationId,
          name: `Pulse Web · ${detectPlatform()}`,
          platform: detectPlatform(),
          user_agent: navigator.userAgent.slice(0, 500),
        });
        deviceId = created.id;
      }
    } catch {
      return { ok: false, reason: "device-not-registered" };
    }

    let sub: PushSubscription | null = null;
    try {
      const existing = await registration.pushManager.getSubscription();
      sub =
        existing ??
        (await registration.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: urlBase64ToUint8Array(publicKey),
        }));
    } catch {
      return { ok: false, reason: "subscribe-failed" };
    }

    if (!sub) return { ok: false, reason: "subscribe-failed" };
    const json = sub.toJSON();
    const payload: PushSubscriptionPayload = {
      endpoint: json.endpoint!,
      expirationTime: json.expirationTime ?? null,
      keys: {
        p256dh: json.keys?.p256dh ?? "",
        auth: json.keys?.auth ?? "",
      },
    };
    if (!payload.keys.p256dh || !payload.keys.auth) {
      return { ok: false, reason: "subscribe-failed" };
    }

    try {
      const { upsertPushSubscription } = await import("@/api/push");
      await upsertPushSubscription(deviceId, payload);
      void qc.invalidateQueries({ queryKey: queryKeys.pushSubscriptions });
      return { ok: true };
    } catch {
      return { ok: false, reason: "subscribe-failed" };
    }
  };

  const unsubscribe = async (): Promise<boolean> => {
    const registration = await ensureServiceWorker();
    const local = await registration?.pushManager?.getSubscription?.();
    if (local) {
      try {
        await local.unsubscribe();
      } catch {
        // Keep going: server-side deletion matters more.
      }
    }
    try {
      const subs = await listPushSubscriptions();
      const endpoint = local?.endpoint;
      for (const sub of subs) {
        if (!endpoint || sub.endpoint === endpoint) {
          await deletePushSubscription(sub.id);
        }
      }
      void qc.invalidateQueries({ queryKey: queryKeys.pushSubscriptions });
      return true;
    } catch {
      return false;
    }
  };

  return { subscribe, unsubscribe };
}

function urlBase64ToUint8Array(base64String: string): Uint8Array<ArrayBuffer> {
  const padding = "=".repeat((4 - (base64String.length % 4)) % 4);
  const base64 = (base64String + padding).replace(/-/g, "+").replace(/_/g, "/");
  const raw = window.atob(base64);
  const buffer = new ArrayBuffer(raw.length);
  const output = new Uint8Array(buffer);
  for (let i = 0; i < raw.length; i++) output[i] = raw.charCodeAt(i);
  return output;
}
