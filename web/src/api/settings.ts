import { requestData } from "./client";
import type { SettingsResource, UpdateSettingsRequest } from "./types";

export function getSettings(): Promise<SettingsResource> {
  return requestData<SettingsResource>("/api/v1/settings");
}

export function updateSettings(input: UpdateSettingsRequest): Promise<SettingsResource> {
  return requestData<SettingsResource>("/api/v1/settings", { method: "PATCH", body: input });
}
