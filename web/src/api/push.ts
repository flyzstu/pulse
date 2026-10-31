import { requestData, request } from "./client";
import type { PushSubscriptionResource } from "./types";

export function getVapidPublicKey(): Promise<string> {
  return requestData<{ public_key: string }>("/api/v1/push/vapid-public-key").then((d) => d.public_key);
}

export function listPushSubscriptions(): Promise<PushSubscriptionResource[]> {
  return requestData<PushSubscriptionResource[]>("/api/v1/push/subscriptions");
}

export interface PushSubscriptionPayload {
  endpoint: string;
  expirationTime?: number | null;
  keys: { p256dh: string; auth: string };
}

export function upsertPushSubscription(deviceId: string, subscription: PushSubscriptionPayload): Promise<PushSubscriptionResource> {
  return requestData<PushSubscriptionResource>("/api/v1/push/subscriptions", {
    method: "POST",
    body: { device_id: deviceId, subscription },
  });
}

export function deletePushSubscription(id: string): Promise<void> {
  return request<void>(`/api/v1/push/subscriptions/${id}`, { method: "DELETE", empty: true });
}
