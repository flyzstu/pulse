import { requestData, request } from "./client";
import type { CreatedSource, Source, SourceType } from "./types";

export function listSources(): Promise<Source[]> {
  return requestData<Source[]>("/api/v1/sources");
}

export function createSource(input: { name: string; type: SourceType; description?: string }): Promise<CreatedSource> {
  return requestData<CreatedSource>("/api/v1/sources", { method: "POST", body: input });
}

export function updateSource(id: string, input: { name?: string; description?: string; enabled?: boolean }): Promise<Source> {
  return requestData<Source>(`/api/v1/sources/${id}`, { method: "PATCH", body: input });
}

/** Contract: deletion is a soft disable. */
export function deleteSource(id: string): Promise<void> {
  return request<void>(`/api/v1/sources/${id}`, { method: "DELETE", empty: true });
}

export function rotateSourceKey(id: string): Promise<{ api_key: string; key_prefix: string }> {
  return requestData<{ api_key: string; key_prefix: string }>(`/api/v1/sources/${id}/rotate-key`, { method: "POST" });
}
