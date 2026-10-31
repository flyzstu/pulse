import { requestData, request } from "./client";
import type { Channel } from "./types";

export function listChannels(): Promise<Channel[]> {
  return requestData<Channel[]>("/api/v1/channels");
}

export function createChannel(input: { slug: string; name: string; description?: string }): Promise<Channel> {
  return requestData<Channel>("/api/v1/channels", { method: "POST", body: input });
}

export function updateChannel(id: string, input: { name?: string; description?: string }): Promise<Channel> {
  return requestData<Channel>(`/api/v1/channels/${id}`, { method: "PATCH", body: input });
}

export function deleteChannel(id: string): Promise<void> {
  return request<void>(`/api/v1/channels/${id}`, { method: "DELETE", empty: true });
}
