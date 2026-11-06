import { requestData, request } from "./client";
import type { Device, DeviceChannelSubscription, DevicePlatform, UpdateDeviceRequest, UpdateDeviceSubscriptionsRequest } from "./types";

export function listDevices(): Promise<Device[]> {
  return requestData<Device[]>("/api/v1/devices");
}

export function registerDevice(input: {
  installation_id: string;
  name: string;
  platform: DevicePlatform;
  user_agent?: string;
}): Promise<Device> {
  return requestData<Device>("/api/v1/devices/register", { method: "POST", body: input });
}

export function revokeDevice(id: string): Promise<void> {
  return request<void>(`/api/v1/devices/${id}`, { method: "DELETE", empty: true });
}
export function updateDevice(id: string, input: UpdateDeviceRequest): Promise<Device> {
  return requestData<Device>(`/api/v1/devices/${id}`, { method: "PATCH", body: input });
}
export function testDevice(id: string): Promise<{ success: boolean; message: string }> {
  return requestData<{ success: boolean; message: string }>(`/api/v1/devices/${id}/test`, {
    method: "POST",
  });
}

export function getDeviceSubscriptions(deviceId: string): Promise<DeviceChannelSubscription[]> {
  return requestData<DeviceChannelSubscription[]>(`/api/v1/devices/${deviceId}/subscriptions`);
}

export function updateDeviceSubscriptions(
  deviceId: string,
  input: UpdateDeviceSubscriptionsRequest,
): Promise<DeviceChannelSubscription[]> {
  return requestData<DeviceChannelSubscription[]>(`/api/v1/devices/${deviceId}/subscriptions`, {
    method: "PUT",
    body: input,
  });
}

/* ------------------------- current installation identity ------------------- */

const INSTALLATION_KEY = "pulse.installation_id";

/** Client-generated stable installation ID (contract: min 8, max 128 chars). */
export function getInstallationId(): string {
  let id = localStorage.getItem(INSTALLATION_KEY);
  if (!id || id.length < 8) {
    id = crypto.randomUUID().replace(/-/g, "");
    localStorage.setItem(INSTALLATION_KEY, id);
  }
  return id;
}

export function detectPlatform(): DevicePlatform {
  const ua = navigator.userAgent;
  const standalone =
    window.matchMedia("(display-mode: standalone)").matches ||
    (window.navigator as unknown as { standalone?: boolean }).standalone === true;
  const isIOS =
    /iPad|iPhone|iPod/.test(ua) ||
    (ua.includes("Macintosh") && ((navigator as unknown as { maxTouchPoints?: number }).maxTouchPoints ?? 0) > 1);
  const isAndroid = /Android/.test(ua);

  if (isIOS) return standalone ? "ios_pwa" : "web";
  if (isAndroid) return standalone ? "android_pwa" : "web";
  if (!/Mobi/.test(ua)) return standalone ? "desktop_pwa" : "web";
  return "unknown";
}

export function detectDeviceName(): string {
  const ua = navigator.userAgent;
  if (/iPhone/.test(ua)) return "iPhone";
  if (/iPad/.test(ua)) return "iPad";
  if (/Android/.test(ua)) return "Android device";
  if (/Macintosh/.test(ua)) return "Mac";
  if (/Windows/.test(ua)) return "Windows PC";
  if (/Linux/.test(ua) && !/Android/.test(ua)) return "Linux desktop";
  return navigator.platform || "Web browser";
}
